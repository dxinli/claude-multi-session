package session

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/hooks"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

// TestEnsureHookSettingsWritesPrivateFileAndPaneInjectsIt covers the per-session
// settings contract: a 0600 file in the settings directory, the token in the
// hook URL (not the argv), --settings in the pane command, and no --bare or
// --safe-mode. The token survives a rewrite so a service restart does not
// invalidate the settings a running pane already loaded.
func TestEnsureHookSettingsWritesPrivateFileAndPaneInjectsIt(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(Options{
		StateDir:    filepath.Join(dir, "state"),
		SettingsDir: filepath.Join(dir, "settings"),
		HookBaseURL: "http://127.0.0.1:4281",
		ClaudePath:  "/opt/bin/claude",
	})
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{
		meta:       Meta{ID: newID(), ClaudeSessionID: newID(), Cwd: "/work/app"},
		claudePath: "/opt/bin/claude",
		mgr:        m,
	}
	path := m.ensureHookSettings(s)
	if path == "" {
		t.Fatal("ensureHookSettings returned no path")
	}
	if want := filepath.Join(dir, "settings", s.meta.ID+".json"); path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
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
				Type string `json:"type"`
				URL  string `json:"url"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("settings JSON: %v\n%s", err, data)
	}
	wantURL := "http://127.0.0.1:4281/api/hooks/" + s.meta.ID + "/" + token
	if got := doc.Hooks["UserPromptSubmit"][0].Hooks[0].URL; got != wantURL {
		t.Fatalf("hook url = %q, want %q", got, wantURL)
	}

	pane := m.paneCommand(s)
	if !strings.Contains(pane, "--settings") || !strings.Contains(pane, path) {
		t.Fatalf("pane command = %q, want --settings %q", pane, path)
	}
	for _, forbidden := range []string{"--bare", "--safe-mode", token} {
		if strings.Contains(pane, forbidden) {
			t.Errorf("pane command leaks or disables hooks: %q contains %q", pane, forbidden)
		}
	}

	// A rewrite keeps the token: the running claude process may already have
	// loaded the old file and would otherwise start sending an unknown token.
	if again := m.ensureHookSettings(s); again != path {
		t.Fatalf("second ensure returned %q, want %q", again, path)
	}
	if got := s.Meta().HookToken; got != token {
		t.Fatalf("token changed across rewrites: %q -> %q", token, got)
	}
}

// TestCloseRemovesHookSettings checks that closing a Session deletes the file
// that holds its hook credential.
func TestCloseRemovesHookSettings(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(Options{
		StateDir:    filepath.Join(dir, "state"),
		SettingsDir: filepath.Join(dir, "settings"),
		HookBaseURL: "http://127.0.0.1:4281",
	})
	if err != nil {
		t.Fatal(err)
	}
	s := addSession(t, m, "closer", "/work", false, time.Now())
	m.ensureHookSettings(s)
	path := filepath.Join(dir, "settings", s.meta.ID+".json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("settings file missing before close: %v", err)
	}
	if err := m.Close(context.Background(), s.meta.ID); err != nil {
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

// TestActivityTransitionsAndNeedsYouHookPoint checks the generic activity
// states: prompts and tools are running, Stop is done, and #25 has a setter for
// needs_you without #24 ever producing that value.
func TestActivityTransitionsAndNeedsYouHookPoint(t *testing.T) {
	m, _ := newTestManager(t)
	s := &Session{meta: Meta{ID: newID(), Cwd: "/work"}, mgr: m}

	if got := s.Info().Activity; got != "" || s.Info().HooksActive {
		t.Fatalf("initial activity = %q/%v, want unknown", got, s.HooksActive())
	}
	if got := s.ApplyHook(hooks.Event{Kind: "UserPromptSubmit", Prompt: "hi"}); got != ActivityRunning {
		t.Fatalf("after prompt activity = %q, want running", got)
	}
	if !s.Info().HooksActive {
		t.Fatal("hooks are not marked active after an event")
	}
	if got := s.ApplyHook(hooks.Event{Kind: "Stop"}); got != ActivityDone {
		t.Fatalf("after Stop activity = %q, want done", got)
	}
	// A late async PreToolUse must not turn 完成 back into 运行中.
	if got := s.ApplyHook(hooks.Event{Kind: "PreToolUse", ToolName: "Bash", ToolUseID: "t1"}); got != ActivityDone {
		t.Fatalf("after PreToolUse activity = %q, want done left untouched", got)
	}
	// Unknown events cannot clear done either.
	if got := s.ApplyHook(hooks.Event{Kind: "SomeFutureEvent"}); got != ActivityDone {
		t.Fatalf("after an unknown event activity = %q, want done", got)
	}

	// #25's PermissionRequest hook sets needs_you through this setter.
	s.SetActivity(ActivityNeedsYou)
	if got := s.Info().Activity; got != ActivityNeedsYou {
		t.Fatalf("activity = %q, want needs_you", got)
	}
}

// TestLatePreToolUseDoesNotDowngradeToolCard checks the async-hook ordering:
// PreToolUse may arrive after PostToolUse. It may enrich the card's name/input
// but must not replace ok/error with running.
func TestLatePreToolUseDoesNotDowngradeToolCard(t *testing.T) {
	m, _ := newTestManager(t)
	s := &Session{meta: Meta{ID: newID(), Cwd: "/work"}, mgr: m}

	s.ApplyHook(hooks.Event{Kind: "UserPromptSubmit", Prompt: "hi"})
	s.ApplyHook(hooks.Event{
		Kind: "PostToolUse", ToolName: "Bash", ToolUseID: "t1",
		ToolResponse: json.RawMessage(`{"stdout":"done\n"}`),
	})

	find := func() transcript.Item {
		for _, it := range s.LiveItems() {
			if it.ID == "t1" {
				return it
			}
		}
		t.Fatal("tool t1 missing from live items")
		return transcript.Item{}
	}
	first := find()
	if first.Status != "ok" || !strings.Contains(first.Result, "done") {
		t.Fatalf("card after PostToolUse = %+v", first)
	}

	s.ApplyHook(hooks.Event{
		Kind: "PreToolUse", ToolName: "Bash", ToolUseID: "t1",
		ToolInput: json.RawMessage(`{"command":"echo done"}`),
	})
	late := find()
	if late.Status != "ok" || !strings.Contains(late.Result, "done") {
		t.Fatalf("late PreToolUse downgraded the card: %+v", late)
	}
	if len(late.Input) == 0 {
		t.Fatal("late PreToolUse did not merge the input")
	}
}

// TestLiveItemsAreCapped keeps a long-lived Session's memory and Timeline
// payload bounded: only the newest maxLiveItems entries survive.
func TestLiveItemsAreCapped(t *testing.T) {
	m, _ := newTestManager(t)
	s := &Session{meta: Meta{ID: newID(), Cwd: "/work"}, mgr: m}
	total := maxLiveItems + 5
	for i := 0; i < total; i++ {
		s.ApplyHook(hooks.Event{Kind: "UserPromptSubmit", Prompt: fmt.Sprintf("p%d", i)})
	}
	items := s.LiveItems()
	if len(items) != maxLiveItems {
		t.Fatalf("live items = %d, want capped at %d", len(items), maxLiveItems)
	}
	if items[0].Text != "p5" {
		t.Fatalf("oldest kept item = %q, want p5", items[0].Text)
	}
	if last := items[len(items)-1].Text; last != fmt.Sprintf("p%d", total-1) {
		t.Fatalf("newest item = %q", last)
	}
}
