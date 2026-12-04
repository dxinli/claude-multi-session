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
const DefaultConfigFile = `set -g remain-on-exit on
set -g prefix None
set -g mouse off
set -g status off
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

// SetSessionOptions applies the per-session options: no prefix, no status line,
// no mouse, and remain-on-exit so a dead pane keeps its exit code.
func (r *Runner) SetSessionOptions(ctx context.Context, name string) error {
	for _, kv := range [][2]string{
		{"prefix", "None"},
		{"prefix2", "None"},
		{"status", "off"},
		{"mouse", "off"},
		{"remain-on-exit", "on"},
	} {
		if _, err := r.run(ctx, false, "set-option", "-t", name, kv[0], kv[1]); err != nil {
			return err
		}
	}
	// Pin the size so a later attach client does not shrink the window.
	_, err := r.run(ctx, false, "set-option", "-w", "-t", name, "window-size", "manual")
	return err
}

// PaneDead returns whether the pane process has exited, and if so its exit
// code. ok is false when the session does not exist.
func (r *Runner) PaneDead(ctx context.Context, name string) (dead bool, exitCode int, ok bool, err error) {
	out, err := r.run(ctx, false, "display-message", "-p", "-t", name, "#{pane_dead}:#{pane_dead_status}")
	if err != nil {
		if strings.Contains(err.Error(), ErrNoSession.Error()) ||
			strings.Contains(err.Error(), "can't find session") ||
			strings.Contains(err.Error(), "no server running") ||
			strings.Contains(err.Error(), "error connecting") {
			return false, 0, false, nil
		}
		return false, 0, false, err
	}
	parts := strings.SplitN(strings.TrimSpace(out), ":", 2)
	dead = parts[0] == "1"
	if dead && len(parts) == 2 {
		exitCode, _ = strconv.Atoi(parts[1])
	}
	return dead, exitCode, true, nil
}

// CurrentPath returns the pane's current working directory.
func (r *Runner) CurrentPath(ctx context.Context, name string) (string, error) {
	out, err := r.run(ctx, false, "display-message", "-p", "-t", name, "#{pane_current_path}")
	return strings.TrimSpace(out), err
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

// ResizeWindow sets the window size and pins it to manual so later attach
// clients do not override it.
func (r *Runner) ResizeWindow(ctx context.Context, name string, cols, rows int) error {
	_, err := r.run(ctx, false, "resize-window", "-t", name, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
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

// QuoteSingle quotes s for a POSIX shell single-quoted string.
func QuoteSingle(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
