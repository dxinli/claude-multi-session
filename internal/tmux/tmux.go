// Package tmux is a thin adapter over tmux commands on the private socket.
package tmux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Socket is the private tmux socket used for all Session tmux sessions.
const Socket = "cms"

// DefaultConfigFile is the server configuration passed with -f.
//
// Window size follows the attached client, and focus-events passes terminal
// focus reports to claude so its TUI does not print a focus warning.
const DefaultConfigFile = `set -g remain-on-exit on
set -g prefix None
set -g mouse off
set -g status off
set -g focus-events on
set -s terminal-overrides ",xterm-256color:smcup@:rmcup@"
set -g history-limit 10000
set -g default-terminal "xterm-256color"
`

// ErrNoSession means the tmux session does not exist.
var ErrNoSession = errors.New("tmux 会话不存在")

// Runner executes tmux commands. The zero value is valid and shells out to the
// system tmux.
type Runner struct {
	// SocketName overrides Socket; tests use their own.
	SocketName string
	// ConfigPath is passed with -f on commands that may start the server.
	ConfigPath string
}

func (r *Runner) socket() string {
	if r.SocketName != "" {
		return r.SocketName
	}
	return Socket
}

func (r *Runner) args(withConfig bool, rest ...string) []string {
	args := []string{"-L", r.socket()}
	if withConfig && r.ConfigPath != "" {
		args = append(args, "-f", r.ConfigPath)
	}
	return append(args, rest...)
}

// Environ returns the process environment with SHELL and TERM filled in. A
// systemd service usually has no SHELL, and the pane command needs it to start
// the login shell that restores the user's PATH.
func Environ() []string {
	env := os.Environ()
	if os.Getenv("SHELL") == "" {
		env = append(env, "SHELL="+defaultShell())
	}
	if os.Getenv("TERM") == "" {
		env = append(env, "TERM=xterm-256color")
	}
	return env
}

func defaultShell() string {
	if st, err := os.Stat("/bin/bash"); err == nil && !st.IsDir() {
		return "/bin/bash"
	}
	return "/bin/sh"
}

func (r *Runner) run(ctx context.Context, withConfig bool, rest ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "tmux", r.args(withConfig, rest...)...)
	cmd.Env = Environ()
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			msg := strings.TrimSpace(string(ee.Stderr))
			if msg == "" {
				msg = err.Error()
			}
			return "", fmt.Errorf("tmux %s: %s", rest[0], msg)
		}
		return "", fmt.Errorf("tmux %s: %w", rest[0], err)
	}
	return string(out), nil
}

// NewSession creates a detached session named name in cwd running the shell
// command command, with the given initial Terminal Size.
func (r *Runner) NewSession(ctx context.Context, name, cwd, command string, cols, rows int) error {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 36
	}
	_, err := r.run(ctx, true, "new-session", "-d", "-s", name, "-c", cwd,
		"-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows), command)
	if err != nil {
		return fmt.Errorf("创建 tmux 会话 %s 失败: %w", name, err)
	}
	return nil
}

// HasSession reports whether the tmux session exists.
func (r *Runner) HasSession(ctx context.Context, name string) bool {
	_, err := r.run(ctx, false, "has-session", "-t", name)
	return err == nil
}

// ListSessions returns the names of all tmux sessions on the socket.
func (r *Runner) ListSessions(ctx context.Context) ([]string, error) {
	out, err := r.run(ctx, false, "list-sessions", "-F", "#{session_name}")
	if err != nil {
		if strings.Contains(err.Error(), "no server running") || strings.Contains(err.Error(), "error connecting") {
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

// SessionInfo is what ListSessionsDetail reads about one tmux session.
type SessionInfo struct {
	Name        string
	CurrentPath string
	Cols        int
	Rows        int
	// Dead reports a pane whose process exited (remain-on-exit keeps it).
	Dead     bool
	ExitCode int
	// PanePID is the pane's process ID. It lets Reconcile recover a session's
	// Claude Session ID from the command line when metadata was lost.
	PanePID int
}

// paneInfoFormat describes one session's pane. The current directory is last,
// and the fields before it never contain a space, so a directory with spaces
// still parses with a 6-way split. tmux does not expand \t in -F.
const paneInfoFormat = "#{window_width} #{window_height} #{pane_dead} #{pane_dead_status} #{pane_pid} #{pane_current_path}"

// ListSessionsDetail returns every tmux session on the socket with its pane's
// current directory, window size and exit state. No server running means no
// sessions.
func (r *Runner) ListSessionsDetail(ctx context.Context) ([]SessionInfo, error) {
	names, err := r.ListSessions(ctx)
	if err != nil {
		return nil, err
	}
	infos := make([]SessionInfo, 0, len(names))
	for _, name := range names {
		info, err := r.sessionInfo(ctx, name)
		if err != nil {
			if isMissingSession(err) {
				// The session was killed between the two commands; it is gone.
				continue
			}
			return nil, err
		}
		info.Name = name
		infos = append(infos, info)
	}
	return infos, nil
}

// sessionInfo reads one session's pane state.
func (r *Runner) sessionInfo(ctx context.Context, name string) (SessionInfo, error) {
	out, err := r.run(ctx, false, "display-message", "-p", "-t", name, paneInfoFormat)
	if err != nil {
		return SessionInfo{}, err
	}
	return parsePaneInfo(out)
}

// parsePaneInfo parses one paneInfoFormat line. An empty pane_dead_status makes
// one empty field; the current directory is the remainder and may contain
// spaces.
func parsePaneInfo(out string) (SessionInfo, error) {
	line := strings.TrimSuffix(out, "\n")
	parts := strings.SplitN(line, " ", 6)
	if len(parts) < 6 {
		return SessionInfo{}, fmt.Errorf("解析 tmux 窗格信息失败: %q", line)
	}
	cols, _ := strconv.Atoi(parts[0])
	rows, _ := strconv.Atoi(parts[1])
	code, _ := strconv.Atoi(parts[3])
	pid, _ := strconv.Atoi(parts[4])
	return SessionInfo{
		CurrentPath: parts[5],
		Cols:        cols,
		Rows:        rows,
		Dead:        parts[2] == "1",
		ExitCode:    code,
		PanePID:     pid,
	}, nil
}

// SetSessionOptions applies the per-session options: no prefix, no status line,
// no mouse, and remain-on-exit so a dead pane keeps its exit code.
func (r *Runner) SetSessionOptions(ctx context.Context, name string) error {
	for _, kv := range [][2]string{
		{"prefix", "None"},
		{"prefix2", "None"},
		{"status", "off"},
		{"mouse", "off"},
		{"remain-on-exit", "on"},
		{"focus-events", "on"},
	} {
		if _, err := r.run(ctx, false, "set-option", "-t", name, kv[0], kv[1]); err != nil {
			return err
		}
	}
	// Automatic window size: the pane follows the Attach PTY, which carries the
	// browser's Terminal Size. Session.Resize resizes that PTY.
	_, err := r.run(ctx, false, "set-option", "-w", "-t", name, "window-size", "latest")
	return err
}

// PaneDead returns whether the pane process has exited, and if so its exit
// code. ok is false when the session does not exist.
func (r *Runner) PaneDead(ctx context.Context, name string) (dead bool, exitCode int, ok bool, err error) {
	info, err := r.sessionInfo(ctx, name)
	if err != nil {
		if isMissingSession(err) {
			return false, 0, false, nil
		}
		return false, 0, false, err
	}
	return info.Dead, info.ExitCode, true, nil
}

// isMissingSession reports an error caused by a tmux session or server that is
// gone, which callers treat as "not there" rather than a failure.
func isMissingSession(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, ErrNoSession.Error()) ||
		strings.Contains(msg, "can't find session") ||
		strings.Contains(msg, "no server running") ||
		strings.Contains(msg, "error connecting")
}

// CapturePane returns the visible pane content with escape sequences.
func (r *Runner) CapturePane(ctx context.Context, name string) (string, error) {
	return r.run(ctx, false, "capture-pane", "-p", "-e", "-t", name)
}

// PipePane sets output-pipe-command for the session. command == "" removes it.
func (r *Runner) PipePane(ctx context.Context, name, command string) error {
	_, err := r.run(ctx, false, "pipe-pane", "-t", name, command)
	return err
}

// KillSession kills the tmux session; a missing session is not an error.
func (r *Runner) KillSession(ctx context.Context, name string) error {
	_, err := r.run(ctx, false, "kill-session", "-t", name)
	if err != nil && (strings.Contains(err.Error(), "can't find session") ||
		strings.Contains(err.Error(), "no server running") ||
		strings.Contains(err.Error(), "error connecting")) {
		return nil
	}
	return err
}

// AttachCommand returns the argv that attaches to the session. Callers run it
// on a PTY.
func (r *Runner) AttachCommand(name string) []string {
	return []string{"tmux", "-L", r.socket(), "attach-session", "-t", name}
}
