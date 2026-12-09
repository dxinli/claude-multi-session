package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// settingsDoc mirrors the file Claude Code reads through --settings.
type settingsDoc struct {
	Hooks map[string][]struct {
		Hooks []struct {
			Type          string `json:"type"`
			Command       string `json:"command"`
			URL           string `json:"url"`
			Timeout       int    `json:"timeout"`
			Async         bool   `json:"async"`
			StatusMessage string `json:"statusMessage"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func decodeSettings(t *testing.T, data []byte) settingsDoc {
	t.Helper()
	var doc settingsDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("settings is not valid JSON: %v\n%s", err, data)
	}
	return doc
}

// TestBuildSettingsWiresEveryRealtimeHook pins the hook contract: SessionStart
// and PreToolUse must be non-blocking command hooks (HTTP hooks are unsupported
// for SessionStart), every other event is an HTTP hook with a short timeout,
// and PermissionRequest waits for the page with the long approval timeout.
func TestBuildSettingsWiresEveryRealtimeHook(t *testing.T) {
	const (
		baseURL   = "http://127.0.0.1:4281"
		sessionID = "11111111-1111-4111-8111-111111111111"
		token     = "deadbeef"
	)
	data, err := BuildSettings(baseURL, sessionID, token)
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeSettings(t, data)
	wantURL := baseURL + "/api/hooks/" + sessionID + "/" + token

	commandEvents := map[string]string{"SessionStart": "-m 2", "PreToolUse": "-m 1"}
	for name, timeout := range commandEvents {
		matchers, ok := doc.Hooks[name]
		if !ok || len(matchers) != 1 || len(matchers[0].Hooks) != 1 {
			t.Fatalf("%s = %+v, want one handler", name, matchers)
		}
		h := matchers[0].Hooks[0]
		if h.Type != "command" || !h.Async {
			t.Errorf("%s handler = %+v, want an async command hook", name, h)
		}
		if !strings.Contains(h.Command, timeout) || !strings.Contains(h.Command, wantURL) {
			t.Errorf("%s command = %q, want %q and the hook URL", name, h.Command, timeout)
		}
		if !strings.Contains(h.Command, "--data-binary @-") || !strings.HasSuffix(h.Command, "|| true") {
			t.Errorf("%s command = %q, want a curl POST that cannot fail the hook", name, h.Command)
		}
	}

	httpEvents := map[string]int{
		"UserPromptSubmit":   5,
		"PostToolUse":        5,
		"PostToolUseFailure": 5,
		"Stop":               5,
		"SubagentStop":       5,
		"SessionEnd":         1,
	}
	for name, wantTimeout := range httpEvents {
		matchers, ok := doc.Hooks[name]
		if !ok || len(matchers) != 1 || len(matchers[0].Hooks) != 1 {
			t.Fatalf("%s = %+v, want one handler", name, matchers)
		}
		h := matchers[0].Hooks[0]
		if h.Type != "http" {
			t.Errorf("%s type = %q, want http", name, h.Type)
		}
		if h.URL != wantURL {
			t.Errorf("%s url = %q, want %q", name, h.URL, wantURL)
		}
		if h.Timeout != wantTimeout {
			t.Errorf("%s timeout = %d, want %d", name, h.Timeout, wantTimeout)
		}
	}

	permission, ok := doc.Hooks["PermissionRequest"]
	if !ok || len(permission) != 1 || len(permission[0].Hooks) != 1 {
		t.Fatalf("PermissionRequest = %+v, want one handler", permission)
	}
	perm := permission[0].Hooks[0]
	if perm.Type != "http" || perm.URL != wantURL {
		t.Errorf("PermissionRequest handler = %+v, want an HTTP hook at %q", perm, wantURL)
	}
	if perm.Timeout != 600 {
		t.Errorf("PermissionRequest timeout = %d, want 600 seconds", perm.Timeout)
	}
	if perm.StatusMessage != "等待网页审批…" {
		t.Errorf("PermissionRequest statusMessage = %q, want 等待网页审批…", perm.StatusMessage)
	}
	for _, forbidden := range []string{"--bare", "--safe-mode"} {
		if strings.Contains(string(data), forbidden) {
			t.Errorf("settings mention %s; hooks would be disabled", forbidden)
		}
	}
}

// TestWriteSettingsCreatesA0600File checks the on-disk asset: the state
// directory's file mode is the only thing keeping the hook token private.
func TestWriteSettingsCreatesA0600File(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "settings")
	path, err := WriteSettings(dir, "session-1", "http://127.0.0.1:4281", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "session-1.json"); path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := st.Mode().Perm(); mode != 0o600 {
		t.Fatalf("mode = %o, want 600", mode)
	}
	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if mode := dirInfo.Mode().Perm(); mode != 0o700 {
		t.Fatalf("directory mode = %o, want 700", mode)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeSettings(t, data)
	h := doc.Hooks["Stop"][0].Hooks[0]
	if h.URL != "http://127.0.0.1:4281/api/hooks/session-1/secret" {
		t.Fatalf("Stop url = %q", h.URL)
	}

	// Rewriting replaces the content atomically and keeps it private.
	if _, err := WriteSettings(dir, "session-1", "http://127.0.0.1:9", "other"); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "secret") || !strings.Contains(string(data), "other") {
		t.Fatalf("rewritten settings = %s, want the new token only", data)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("settings dir has %d entries, want only the settings file", len(entries))
	}
}

// TestBuildSettingsUsesTheSessionScopedURL keeps two Sessions from sharing a
// token: the path carries both IDs.
func TestBuildSettingsUsesTheSessionScopedURL(t *testing.T) {
	data, err := BuildSettings("http://127.0.0.1:4281/", "s1", "t1")
	if err != nil {
		t.Fatal(err)
	}
	doc := decodeSettings(t, data)
	got := doc.Hooks["UserPromptSubmit"][0].Hooks[0].URL
	if want := "http://127.0.0.1:4281/api/hooks/s1/t1"; got != want {
		t.Fatalf("url = %q, want %q (trailing slash trimmed)", got, want)
	}
}
