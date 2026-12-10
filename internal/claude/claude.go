// Package claude locates and inspects the claude CLI, and builds the shell
// command that runs its TUI in a Session pane.
package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/dxinli/claude-multi-session/internal/shell"
)

// ResolvePath returns the path of the claude executable. A non-empty
// configured path is used as is when it is executable. Otherwise the
// conventional ~/.local/bin/claude and PATH are tried.
func ResolvePath(configured string) (string, error) {
	if configured != "" {
		if isExecutable(configured) {
			return configured, nil
		}
		return "", fmt.Errorf("claude 路径不可执行: %s", configured)
	}

	var tried []string
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, ".local", "bin", "claude")
		tried = append(tried, candidate)
		if isExecutable(candidate) {
			return candidate, nil
		}
	}
	if found, err := exec.LookPath("claude"); err == nil {
		return found, nil
	}
	tried = append(tried, "PATH 中的 claude")
	return "", fmt.Errorf("找不到 claude 可执行文件（已尝试: %v）", tried)
}

func isExecutable(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	return st.Mode()&0o111 != 0
}

// LaunchOptions are the initial claude flags a new Session asks for. Both are
// optional; empty means claude's own default.
type LaunchOptions struct {
	// PermissionMode is passed as --permission-mode (manual, acceptEdits, plan,
	// auto, dontAsk or bypassPermissions).
	PermissionMode string
	// Model is passed as --model (an alias or a full model name).
	Model string
}

// PaneCommand returns the tmux pane command that starts the claude TUI in the
// working directory cwd. A new conversation is started with --session-id and the
// given Claude Session ID; resume continues that conversation with --resume.
// settingsPath, when non-empty, is injected with --settings so the Session's
// hooks merge with the user's own. tmux runs the string with /bin/sh -c, so
// every argument is quoted for that shell with shell.Quote.
//
// PATH is unset first so a service started by systemd finds the login shell's
// PATH instead of the unit's minimal one. The login shell also loads the user's
// startup files, which is where Interactive Commands such as /ship come from.
// --bare and --safe-mode are never used: they disable hooks (ADR-0006).
func PaneCommand(path, sessionID, cwd string, resume bool, settingsPath string) string {
	return PaneCommandWithOptions(path, sessionID, cwd, resume, settingsPath, LaunchOptions{})
}

// PaneCommandWithOptions is PaneCommand plus the initial --permission-mode and
// --model flags chosen in the New Session dialog. They are persisted in the
// Session metadata, so a restart starts with the same choices.
func PaneCommandWithOptions(path, sessionID, cwd string, resume bool, settingsPath string, opts LaunchOptions) string {
	flag := "--session-id "
	if resume {
		flag = "--resume "
	}
	inner := `cd ` + shell.Quote(cwd) + " && exec " + shell.Quote(path) +
		" " + flag + shell.Quote(sessionID)
	if opts.PermissionMode != "" {
		inner += " --permission-mode " + shell.Quote(opts.PermissionMode)
	}
	if opts.Model != "" {
		inner += " --model " + shell.Quote(opts.Model)
	}
	if settingsPath != "" {
		inner += " --settings " + shell.Quote(settingsPath)
	}
	return `unset PATH; exec "$SHELL" -lic ` + shell.Quote(inner)
}
