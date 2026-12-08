package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/shell"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

// installObservedTranscript writes a minimal external transcript under an
// encoded project directory, as Claude Code would.
func installObservedTranscript(t *testing.T, env *testEnv, projectDir, sessionID, cwd, title string) string {
	t.Helper()
	dir := filepath.Join(env.projectsDir, projectDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	marshal := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	events := []string{
		marshal(map[string]any{"type": "mode", "mode": "normal", "sessionId": sessionID}),
		marshal(map[string]any{
			"type": "user", "sessionId": sessionID, "cwd": cwd, "uuid": "u1",
			"parentUuid": nil, "timestamp": "2026-12-08T00:00:00Z",
			"message": map[string]any{"role": "user", "content": "外部会话的提问"},
		}),
		marshal(map[string]any{
			"type": "assistant", "sessionId": sessionID, "cwd": cwd, "uuid": "u2",
			"parentUuid": "u1", "timestamp": "2026-12-08T00:00:01Z",
			"message": map[string]any{
				"id": "m1", "role": "assistant",
				"content": []any{map[string]any{"type": "text", "text": "外部会话的回答"}},
			},
		}),
	}
	if title != "" {
		events = append(events, marshal(map[string]any{"type": "ai-title", "aiTitle": title, "sessionId": sessionID}))
	}
	path := filepath.Join(dir, sessionID+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(events, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestObservedAPIListAndTimeline drives the read-only observed endpoints: the
// list excludes managed Claude Session IDs, the timeline renders the same
// Timeline view model, and a vanished transcript is a 404.
func TestObservedAPIListAndTimeline(t *testing.T) {
	env := newTestEnv(t)
	managed, err := env.mgr.Create(context.Background(), "managed", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), managed.Meta().ID) })
	installTranscriptFixture(t, env, managed, "normal.jsonl")

	id := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	workDir := t.TempDir()
	path := installObservedTranscript(t, env, transcript.EncodeProjectDir(workDir), id, workDir, "外部只读会话")
	if err := env.mgr.RefreshObserved(); err != nil {
		t.Fatal(err)
	}

	resp, _ := http.Get(env.srvURL + "/api/observed")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated observed list = %d, want 401", resp.StatusCode)
	}

	resp, data := env.req(t, http.MethodGet, "/api/observed", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("observed list = %d (%s), want 200", resp.StatusCode, data)
	}
	var list []session.ObservedInfo
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("decode observed list %q: %v", data, err)
	}
	if len(list) != 1 {
		t.Fatalf("observed list = %d entries, want only the external session: %s", len(list), data)
	}
	got := list[0]
	if got.ClaudeSessionID != id || got.Cwd != workDir || got.Name != "外部只读会话" {
		t.Fatalf("observed entry = %+v", got)
	}
	if !got.Active {
		t.Fatalf("fresh transcript active = false, want true")
	}

	resp, data = env.req(t, http.MethodGet, "/api/observed/"+id+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("observed timeline = %d (%s), want 200", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if tl.SessionID != id || tl.Cwd != workDir {
		t.Fatalf("timeline identity = %q/%q", tl.SessionID, tl.Cwd)
	}
	if len(tl.Items) != 2 || tl.Items[0].Role != "user" || tl.Items[1].Role != "assistant" {
		t.Fatalf("timeline items = %+v", tl.Items)
	}

	resp, _ = env.req(t, http.MethodGet, "/api/observed/missing/timeline", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown observed timeline = %d, want 404", resp.StatusCode)
	}
	resp, _ = env.req(t, http.MethodGet, "/api/observed/"+id+"/timeline?limit=0", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad observed timeline query = %d, want 400", resp.StatusCode)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := env.mgr.RefreshObserved(); err != nil {
		t.Fatal(err)
	}
	resp, _ = env.req(t, http.MethodGet, "/api/observed/"+id+"/timeline", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("timeline of a removed transcript = %d, want 404", resp.StatusCode)
	}
}

// TestObservedResumeEndpoint takes over an observed session through the API.
// The production pane builder runs with a stub claude executable that records
// its argv, so the test sees the real --resume <id> invocation without starting
// the actual claude.
func TestObservedResumeEndpoint(t *testing.T) {
	stubDir := t.TempDir()
	argvPath := filepath.Join(stubDir, "argv")
	stubPath := filepath.Join(stubDir, "stub-claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + shell.Quote(argvPath) + "\nsleep 30\n"
	if err := os.WriteFile(stubPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newTestEnvDefaultPane(t, stubPath)

	id := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	workDir := t.TempDir()
	installObservedTranscript(t, env, transcript.EncodeProjectDir(workDir), id, workDir, "待接管")
	if err := env.mgr.RefreshObserved(); err != nil {
		t.Fatal(err)
	}

	resp, _ := http.Post(env.srvURL+"/api/observed/"+id+"/resume", "application/json", strings.NewReader("{}"))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated resume = %d, want 401", resp.StatusCode)
	}

	resp, data := env.req(t, http.MethodPost, "/api/observed/"+id+"/resume", `{"name":"接管后"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("resume = %d (%s), want 201", resp.StatusCode, data)
	}
	var info session.Info
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), info.ID) })
	sess, ok := env.mgr.Get(info.ID)
	if !ok {
		t.Fatalf("resumed Session %q is not in the manager", info.ID)
	}
	meta := sess.Meta()
	if meta.Cwd != workDir {
		t.Errorf("resumed cwd = %q, want %q", meta.Cwd, workDir)
	}
	if meta.ClaudeSessionID != id {
		t.Errorf("resumed Claude Session ID = %q, want %q", meta.ClaudeSessionID, id)
	}
	if meta.Name != "接管后" {
		t.Errorf("resumed name = %q, want the requested name", meta.Name)
	}

	// The stub pane's argv proves the new Session actually resumes the transcript.
	deadline := time.Now().Add(10 * time.Second)
	var argv string
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(argvPath)
		if err == nil && len(b) > 0 {
			argv = string(b)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if argv == "" {
		t.Fatal("stub pane did not run")
	}
	if !strings.Contains(argv, "--resume") || !strings.Contains(argv, id) {
		t.Fatalf("stub pane argv = %q, want --resume %s", argv, id)
	}

	// The managed Session is in the managed list, and the observed entry is gone
	// because its Claude Session ID is now managed.
	resp, data = env.req(t, http.MethodGet, "/api/sessions", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sessions list = %d", resp.StatusCode)
	}
	var sessions []session.Info
	if err := json.Unmarshal(data, &sessions); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range sessions {
		if s.ID == info.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("resumed Session missing from the managed list: %s", data)
	}
	resp, data = env.req(t, http.MethodGet, "/api/observed", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("observed list after resume = %d", resp.StatusCode)
	}
	var observed []session.ObservedInfo
	if err := json.Unmarshal(data, &observed); err != nil {
		t.Fatal(err)
	}
	if len(observed) != 0 {
		t.Fatalf("observed list after takeover = %s, want empty", data)
	}

	// Repeating the takeover is a conflict rather than a second tmux pane on
	// the same transcript.
	resp, _ = env.req(t, http.MethodPost, "/api/observed/"+id+"/resume", "{}")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second resume = %d, want 409", resp.StatusCode)
	}

	// Unknown IDs and unusable Working Directories are client errors.
	resp, _ = env.req(t, http.MethodPost, "/api/observed/missing/resume", "{}")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("resume of an unknown observed ID = %d, want 404", resp.StatusCode)
	}

	noCwdID := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	noCwdPath := filepath.Join(env.projectsDir, "-tmp-no-cwd-api", noCwdID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(noCwdPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(noCwdPath, []byte(fmt.Sprintf(`{"type":"mode","sessionId":%q}`+"\n", noCwdID)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := env.mgr.RefreshObserved(); err != nil {
		t.Fatal(err)
	}
	resp, data = env.req(t, http.MethodPost, "/api/observed/"+noCwdID+"/resume", "{}")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("resume without a cwd = %d (%s), want 400", resp.StatusCode, data)
	}

	goneID := "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	goneCwd := filepath.Join(t.TempDir(), "gone")
	installObservedTranscript(t, env, "-tmp-gone-api", goneID, goneCwd, "")
	if err := env.mgr.RefreshObserved(); err != nil {
		t.Fatal(err)
	}
	resp, data = env.req(t, http.MethodPost, "/api/observed/"+goneID+"/resume", "{}")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("resume with a nonexistent cwd = %d (%s), want 400", resp.StatusCode, data)
	}
}
