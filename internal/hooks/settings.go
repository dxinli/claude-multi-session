// Package hooks builds the per-session Claude Code settings that point hooks
// at this service, and reads the workspace-trust record Claude Code keeps.
package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/dxinli/claude-multi-session/internal/shell"
)

// HTTP hook timeouts, in seconds. They are deliberately short: a hook that
// cannot reach the service must not stall the TUI. SessionEnd gets one second
// because the process is already going away. PermissionRequest is the one
// deliberately long hook: it waits for a decision from the page, and on timeout
// the service answers with no decision so the native prompt appears.
const (
	httpHookTimeout       = 5
	endHookTimeout        = 1
	permissionHookTimeout = 600
)

// PermissionStatusMessage is shown on the TUI spinner while the page holds a
// PermissionRequest open.
const PermissionStatusMessage = "等待网页审批…"

// httpHookEvents are the events that support an HTTP hook and are needed for
// the realtime Timeline. SessionStart and PreToolUse are not here: SessionStart
// does not support HTTP hooks, and both must never block the TUI, so they use
// asynchronous command hooks instead.
var httpHookEvents = []string{
	"UserPromptSubmit",
	"PostToolUse",
	"PostToolUseFailure",
	"Stop",
	"SubagentStop",
	"SessionEnd",
}

type settingsFile struct {
	Hooks map[string][]hookMatcher `json:"hooks"`
}

type hookMatcher struct {
	Hooks []hookHandler `json:"hooks"`
}

type hookHandler struct {
	Type          string `json:"type"`
	Command       string `json:"command,omitempty"`
	URL           string `json:"url,omitempty"`
	Timeout       int    `json:"timeout,omitempty"`
	Async         bool   `json:"async,omitempty"`
	StatusMessage string `json:"statusMessage,omitempty"`
}

// BuildSettings returns the JSON settings file for one Session. baseURL is the
// loopback service root; the Session ID and token live in the URL path, so the
// token never appears in the claude argv. The file is meant to be injected with
// `claude --settings <path>`, which merges these hooks with the user's own.
func BuildSettings(baseURL, sessionID, token string) ([]byte, error) {
	url := HookURL(baseURL, sessionID, token)
	settings := settingsFile{Hooks: map[string][]hookMatcher{
		"SessionStart": {{Hooks: []hookHandler{{
			Type:    "command",
			Command: curlCommand(url, 2),
			Async:   true,
		}}}},
		"PreToolUse": {{Hooks: []hookHandler{{
			Type:    "command",
			Command: curlCommand(url, 1),
			Async:   true,
		}}}},
	}}
	for _, name := range httpHookEvents {
		timeout := httpHookTimeout
		if name == "SessionEnd" {
			timeout = endHookTimeout
		}
		settings.Hooks[name] = []hookMatcher{{Hooks: []hookHandler{{
			Type:    "http",
			URL:     url,
			Timeout: timeout,
		}}}}
	}
	// PermissionRequest decides whether the TUI shows its native prompt: the
	// service holds the hook open while the page displays a card, and answers
	// with no decision when the page does not (fail-open, ADR-0006).
	settings.Hooks["PermissionRequest"] = []hookMatcher{{Hooks: []hookHandler{{
		Type:          "http",
		URL:           url,
		Timeout:       permissionHookTimeout,
		StatusMessage: PermissionStatusMessage,
	}}}}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// HookURL is the endpoint the per-session settings point at.
func HookURL(baseURL, sessionID, token string) string {
	return strings.TrimRight(baseURL, "/") + "/api/hooks/" + sessionID + "/" + token
}

// curlCommand posts the hook payload from stdin. The trailing `|| true` keeps a
// missing curl or an unreachable service from affecting claude; async command
// hooks cannot return a decision anyway.
func curlCommand(url string, seconds int) string {
	return "curl -sS -m " + strconv.Itoa(seconds) +
		" -X POST --data-binary @- " + shell.Quote(url) +
		" >/dev/null 2>&1 || true"
}

// WriteSettings writes the settings file for sessionID under dir and returns
// its path. The directory is 0700 and the file 0600: the token is a credential
// for the hook endpoint. The write is atomic, so claude never reads a partial
// file.
func WriteSettings(dir, sessionID, baseURL, token string) (string, error) {
	data, err := BuildSettings(baseURL, sessionID, token)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, sessionID+".json")
	tmp, err := os.CreateTemp(dir, ".settings-*.json")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(name, path); err != nil {
		return "", fmt.Errorf("写入 hook settings 失败: %w", err)
	}
	return path, nil
}
