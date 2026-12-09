package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/tmux"
)

// newHookTestManager builds a Manager with hook settings enabled on a private
// tmux socket and a stub pane, so Create can be driven through the public API
// without starting claude (DESIGN §15).
func newHookTestManager(t *testing.T) (*Manager, string) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux 不可用，跳过会话创建测试")
	}
	socket := fmt.Sprintf("cms_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	runner := &tmux.Runner{SocketName: socket}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})
	dir := t.TempDir()
	settingsDir := filepath.Join(dir, "settings")
	m, err := NewManager(Options{
		Runner:      runner,
		StateDir:    filepath.Join(dir, "state"),
		SettingsDir: settingsDir,
		HookBaseURL: "http://127.0.0.1:4281",
		PaneCommand: func(*Session) string { return "exec sleep 30" },
		Logger:      &stubLogger{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, settingsDir
}

// TestCreateWritesPrivateHookSettings covers the per-session settings contract
// through the public Manager: Create writes a 0600 file in SettingsDir whose
// hook URL carries the Session's token and whose hook list covers every event
// this service consumes. The --settings pane argv shape is covered by
// internal/claude's TestPaneCommandInjectsSettings.
func TestCreateWritesPrivateHookSettings(t *testing.T) {
	m, settingsDir := newHookTestManager(t)
	ctx := context.Background()
	s, err := m.Create(ctx, "hooked", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })

	path := filepath.Join(settingsDir, s.Meta().ID+".json")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("settings mode = %o, want 600", st.Mode().Perm())
	}
	token := s.Meta().HookToken
	if token == "" {
		t.Fatal("Session has no hook token; the endpoint could not authenticate it")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Type          string `json:"type"`
				Command       string `json:"command"`
				URL           string `json:"url"`
				Timeout       int    `json:"timeout"`
				StatusMessage string `json:"statusMessage"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("settings JSON: %v\n%s", err, data)
	}
	wantURL := "http://127.0.0.1:4281/api/hooks/" + s.Meta().ID + "/" + token
	if got := doc.Hooks["UserPromptSubmit"][0].Hooks[0].URL; got != wantURL {
		t.Fatalf("hook url = %q, want %q", got, wantURL)
	}
	// SessionStart and PreToolUse cannot use HTTP hooks without blocking the
	// TUI, so they carry the same URL inside an async curl command.
	for _, event := range []string{"SessionStart", "PreToolUse"} {
		h := doc.Hooks[event][0].Hooks[0]
		if h.Type != "command" || !strings.Contains(h.Command, wantURL) {
			t.Fatalf("%s hook = %+v, want an async command carrying %q", event, h, wantURL)
		}
	}
	wantEvents := []string{
		"SessionStart", "PreToolUse", "UserPromptSubmit", "PostToolUse",
		"PostToolUseFailure", "Stop", "SubagentStop", "SessionEnd", "PermissionRequest",
	}
	if len(doc.Hooks) != len(wantEvents) {
		t.Fatalf("hook events = %v, want %v", keysOf(doc.Hooks), wantEvents)
	}
	for _, event := range wantEvents {
		if _, ok := doc.Hooks[event]; !ok {
			t.Fatalf("settings lacks the %s hook: %v", event, keysOf(doc.Hooks))
		}
	}
	// PermissionRequest is the one deliberately long HTTP hook: it blocks the
	// TUI while the page shows a card, and fails open after the timeout.
	perm := doc.Hooks["PermissionRequest"][0].Hooks[0]
	if perm.Type != "http" || perm.URL != wantURL || perm.Timeout != 600 ||
		perm.StatusMessage != "等待网页审批…" {
		t.Fatalf("PermissionRequest hook = %+v, want http 600 with statusMessage", perm)
	}
}

func keysOf[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// TestCloseRemovesHookSettings checks that closing a Session deletes the file
// that holds its hook credential.
func TestCloseRemovesHookSettings(t *testing.T) {
	m, settingsDir := newHookTestManager(t)
	ctx := context.Background()
	s, err := m.Create(ctx, "closer", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	path := filepath.Join(settingsDir, s.Meta().ID+".json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings file missing before close: %v", err)
	}
	if err := m.Close(ctx, s.Meta().ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("settings file still exists after close: %v", err)
	}
}

// TestInfoReportsWorkspaceTrust checks the trust bit the page uses for the
// "请先在终端接受信任" hint; the reader is injected so the test does not touch
// the real ~/.claude.json.
func TestInfoReportsWorkspaceTrust(t *testing.T) {
	m, _ := newTestManager(t)
	m.opts.TrustReader = func(cwd string) bool { return cwd == "/trusted/repo" }
	trusted := addSession(t, m, "trusted", "/trusted/repo", false, time.Now())
	untrusted := addSession(t, m, "untrusted", "/other", false, time.Now())

	if !trusted.Info().Trusted {
		t.Fatal("trusted Session reports trusted=false")
	}
	if untrusted.Info().Trusted {
		t.Fatal("untrusted Session reports trusted=true")
	}
}
