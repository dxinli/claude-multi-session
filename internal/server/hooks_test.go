package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

func hookPath(sess *session.Session) string {
	return "/api/hooks/" + sess.Meta().ID + "/" + sess.Meta().HookToken
}

func hookBody(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func createHookSession(t *testing.T, env *testEnv) *session.Session {
	t.Helper()
	sess, err := env.mgr.Create(context.Background(), "hooks", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })
	return sess
}

// TestHookSettingsWrittenForNewSession checks the managed-Session side of the
// contract: the settings file exists at the state directory, is private, and
// carries the Session's token; the token never leaks through the session API.
func TestHookSettingsWrittenForNewSession(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)

	path := filepath.Join(env.cfg.StateDir, "settings", sess.Meta().ID+".json")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("settings file: %v", err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("settings mode = %o, want 600", st.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	token := sess.Meta().HookToken
	if token == "" || !strings.Contains(string(data), "/api/hooks/"+sess.Meta().ID+"/"+token) {
		t.Fatalf("settings does not carry the session token:\n%s", data)
	}

	// The list must not expose the credential.
	_, listData := env.req(t, http.MethodGet, "/api/sessions", "")
	if strings.Contains(string(listData), "hookToken") || strings.Contains(string(listData), token) {
		t.Fatalf("session list leaks the hook token: %s", listData)
	}
}

// TestHookEndpointRejectsBadRequests covers the authentication and input
// boundary: loopback-only, session-scoped constant-time token, size cap and
// malformed JSON. Claude must get a fast error, not a stuck hook.
func TestHookEndpointRejectsBadRequests(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	id := sess.Meta().ID
	token := sess.Meta().HookToken
	valid := hookBody(t, map[string]any{"hook_event_name": "Stop", "session_id": sess.Meta().ClaudeSessionID})

	// A tailnet address is rejected even with the right token and session.
	req := httptest.NewRequest(http.MethodPost, "/api/hooks/"+id+"/"+token, strings.NewReader(valid))
	req.RemoteAddr = "100.64.0.1:5555"
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback hook = %d, want 403", rec.Code)
	}

	cases := []struct {
		name   string
		path   string
		body   string
		status int
	}{
		{"wrong token", "/api/hooks/" + id + "/wrong", valid, http.StatusUnauthorized},
		{"missing session", "/api/hooks/missing/" + token, valid, http.StatusNotFound},
		{"invalid JSON", "/api/hooks/" + id + "/" + token, `{"hook_event_name":`, http.StatusBadRequest},
		{"missing event name", "/api/hooks/" + id + "/" + token, `{"tool_name":"Bash"}`, http.StatusBadRequest},
		{"oversized", "/api/hooks/" + id + "/" + token,
			`{"hook_event_name":"Stop","padding":"` + strings.Repeat("x", maxHookBodyBytes) + `"}`,
			http.StatusRequestEntityTooLarge},
	}
	for _, c := range cases {
		resp, data := env.req(t, http.MethodPost, c.path, c.body)
		if resp.StatusCode != c.status {
			t.Errorf("%s = %d (%s), want %d", c.name, resp.StatusCode, data, c.status)
		}
	}
}

// TestSessionStartClearRebindsClaudeSession checks the /clear path: the CLI
// continues under a new Claude Session ID without restarting the pane, so the
// managed Session must adopt it and persist it. Timeline then reads the new
// transcript instead of the cleared one.
func TestSessionStartClearRebindsClaudeSession(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	old := sess.Meta().ClaudeSessionID
	path := hookPath(sess)
	const fresh = "22222222-2222-4222-8222-222222222222"

	post := func(t *testing.T, source string) {
		t.Helper()
		body := hookBody(t, map[string]any{
			"hook_event_name": "SessionStart",
			"source":          source,
			"session_id":      fresh,
		})
		resp, data := env.req(t, http.MethodPost, path, body)
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("SessionStart(%s) = %d (%s), want 204", source, resp.StatusCode, data)
		}
	}

	// Other SessionStart sources (startup, compact) keep the conversation.
	for _, source := range []string{"startup", "compact"} {
		post(t, source)
		if got := sess.Meta().ClaudeSessionID; got != old {
			t.Fatalf("SessionStart(%s) rebinding ID from %q to %q, want unchanged", source, old, got)
		}
	}

	post(t, "clear")
	if got := sess.Meta().ClaudeSessionID; got != fresh {
		t.Fatalf("after /clear Claude Session ID = %q, want %q", got, fresh)
	}

	// sessions.json must carry the new ID, so a restart or service reload
	// resumes the conversation the user is in.
	raw, err := os.ReadFile(filepath.Join(env.cfg.StateDir, "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var metas []session.Meta
	if err := json.Unmarshal(raw, &metas); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range metas {
		if m.ID == sess.Meta().ID {
			found = true
			if m.ClaudeSessionID != fresh {
				t.Fatalf("persisted Claude Session ID = %q, want %q", m.ClaudeSessionID, fresh)
			}
		}
	}
	if !found {
		t.Fatal("Session missing from sessions.json")
	}

	// The Timeline now names the new conversation. It has no file yet, which is
	// the normal pending state after /clear, not the old page.
	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d (%s)", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if tl.SessionID != fresh || !tl.Pending {
		t.Fatalf("timeline session = %q pending=%v, want %q pending", tl.SessionID, tl.Pending, fresh)
	}
}

// TestHookEndpointDrivesActivityAndLiveTimeline walks the realtime events the
// page renders: a prompt, a running tool, its result, failures, completion and
// the end notice.
func TestHookEndpointDrivesActivityAndLiveTimeline(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	path := hookPath(sess)
	claudeID := sess.Meta().ClaudeSessionID

	post := func(t *testing.T, payload map[string]any) {
		t.Helper()
		payload["session_id"] = claudeID
		resp, data := env.req(t, http.MethodPost, path, hookBody(t, payload))
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("hook %v = %d (%s), want 204", payload["hook_event_name"], resp.StatusCode, data)
		}
	}
	activity := func(t *testing.T) (session.Activity, bool) {
		t.Helper()
		_, data := env.req(t, http.MethodGet, "/api/sessions", "")
		for _, info := range decodeList(t, data) {
			if info.ID == sess.Meta().ID {
				return info.Activity, info.HooksActive
			}
		}
		t.Fatal("Session missing from the list")
		return "", false
	}
	timeline := func(t *testing.T) transcript.Timeline {
		t.Helper()
		resp, data := env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/timeline", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("timeline = %d (%s)", resp.StatusCode, data)
		}
		var tl transcript.Timeline
		if err := json.Unmarshal(data, &tl); err != nil {
			t.Fatalf("decode timeline: %v", err)
		}
		return tl
	}

	if a, active := activity(t); a != "" || active {
		t.Fatalf("initial activity = %q/%v, want unknown", a, active)
	}

	post(t, map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "检查构建"})
	if a, active := activity(t); a != session.ActivityRunning || !active {
		t.Fatalf("after prompt activity = %q/%v, want running and hooks active", a, active)
	}
	tl := timeline(t)
	if len(tl.LiveItems) != 1 || tl.LiveItems[0].Kind != "message" || tl.LiveItems[0].Role != "user" {
		t.Fatalf("live items after prompt = %+v", tl.LiveItems)
	}

	post(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"tool_input":      map[string]any{"command": "echo hi", "description": "say hi"},
	})
	tl = timeline(t)
	var tool *transcript.Item
	for i := range tl.LiveItems {
		if tl.LiveItems[i].ID == "toolu_1" {
			tool = &tl.LiveItems[i]
		}
	}
	if tool == nil || tool.Kind != "tool" || tool.Status != "running" || tool.Name != "Bash" {
		t.Fatalf("live tool after PreToolUse = %+v", tl.LiveItems)
	}

	post(t, map[string]any{
		"hook_event_name": "PostToolUse",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"tool_input":      map[string]any{"command": "echo hi"},
		"tool_response":   map[string]any{"stdout": "hi\n"},
	})
	tl = timeline(t)
	found := 0
	for _, it := range tl.LiveItems {
		if it.ID == "toolu_1" {
			found++
			if it.Status != "ok" || !strings.Contains(it.Result, "hi") {
				t.Fatalf("tool after PostToolUse = %+v, want ok with stdout", it)
			}
		}
	}
	if found != 1 {
		t.Fatalf("toolu_1 appears %d times, want one card", found)
	}

	post(t, map[string]any{
		"hook_event_name": "PostToolUseFailure",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"error":           "boom",
	})
	tl = timeline(t)
	for _, it := range tl.LiveItems {
		if it.ID == "toolu_1" {
			if it.Status != "error" || it.Result != "boom" {
				t.Fatalf("tool after failure = %+v", it)
			}
		}
	}

	post(t, map[string]any{"hook_event_name": "Stop"})
	if a, _ := activity(t); a != session.ActivityDone {
		t.Fatalf("activity after Stop = %q, want done", a)
	}
	// PreToolUse is async and can arrive after Stop; it must not clear 完成.
	post(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Read", "tool_use_id": "toolu_2"})
	if a, _ := activity(t); a != session.ActivityDone {
		t.Fatalf("activity after a late PreToolUse = %q, want done", a)
	}
	// A future/unknown hook event proves hooks are alive without guessing at
	// the Activity, so done stays done.
	post(t, map[string]any{"hook_event_name": "SomeFutureEvent"})
	if a, _ := activity(t); a != session.ActivityDone {
		t.Fatalf("activity after an unknown event = %q, want done", a)
	}
	post(t, map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "继续"})
	if a, _ := activity(t); a != session.ActivityRunning {
		t.Fatalf("activity after the next prompt = %q, want running", a)
	}
	post(t, map[string]any{"hook_event_name": "SessionEnd", "reason": "exit"})
	if a, _ := activity(t); a != session.ActivityDone {
		t.Fatalf("activity after SessionEnd = %q, want done", a)
	}
	tl = timeline(t)
	var ended bool
	for _, it := range tl.LiveItems {
		if it.Kind == "notice" && strings.Contains(it.Text, "会话已结束") {
			ended = true
		}
	}
	if !ended {
		t.Fatalf("timeline live items lack the SessionEnd notice: %+v", tl.LiveItems)
	}
}

// TestHookEndpointFoldsIntoTranscript checks reconciliation at the API: a hook
// result updates the Transcript's Tool Card instead of adding a duplicate, and
// a prompt already in the Transcript is not mirrored again.
func TestHookEndpointFoldsIntoTranscript(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	installTranscriptFixture(t, env, sess, "normal.jsonl")
	id := sess.Meta().ID
	path := hookPath(sess)

	post := func(t *testing.T, v any) {
		t.Helper()
		resp, data := env.req(t, http.MethodPost, path, hookBody(t, v))
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("hook = %d (%s), want 204", resp.StatusCode, data)
		}
	}

	post(t, map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "请检查构建"})
	post(t, map[string]any{
		"hook_event_name": "PostToolUseFailure",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_bash",
		"error":           "hook says failed",
	})
	post(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Read",
		"tool_use_id":     "toolu_live",
		"tool_input":      map[string]any{"file_path": "/work/new.go"},
	})

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d (%s)", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}

	bashCards := 0
	for _, it := range tl.Items {
		if it.ID == "toolu_bash" {
			bashCards++
			if it.Status != "error" || it.Result != "hook says failed" {
				t.Fatalf("transcript Bash card = %+v, want the hook failure overlaid", it)
			}
			if it.Diff != nil {
				t.Fatalf("overlay invented a diff: %+v", it)
			}
		}
	}
	if bashCards != 1 {
		t.Fatalf("toolu_bash appears %d times in items, want one", bashCards)
	}
	for _, it := range tl.LiveItems {
		if it.ID == "toolu_bash" {
			t.Fatalf("toolu_bash was duplicated into liveItems: %+v", it)
		}
		if it.Kind == "message" && it.Role == "user" && strings.Contains(it.Text, "请检查构建") {
			t.Fatalf("prompt already in the Transcript was mirrored again: %+v", it)
		}
	}
	var liveTool bool
	for _, it := range tl.LiveItems {
		if it.ID == "toolu_live" && it.Status == "running" {
			liveTool = true
		}
	}
	if !liveTool {
		t.Fatalf("new live tool missing from liveItems: %+v", tl.LiveItems)
	}
}

// TestHookEndpointLatePreToolUseKeepsToolResult checks the async-hook ordering
// at the API: PreToolUse may arrive after PostToolUse. It may enrich the card's
// name/input but must not replace ok/error with running.
func TestHookEndpointLatePreToolUseKeepsToolResult(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	path := hookPath(sess)

	post := func(t *testing.T, v any) {
		t.Helper()
		resp, data := env.req(t, http.MethodPost, path, hookBody(t, v))
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("hook = %d (%s), want 204", resp.StatusCode, data)
		}
	}
	find := func(t *testing.T, tl transcript.Timeline) transcript.Item {
		t.Helper()
		for _, it := range tl.LiveItems {
			if it.ID == "toolu_1" {
				return it
			}
		}
		t.Fatalf("toolu_1 missing from liveItems: %+v", tl.LiveItems)
		return transcript.Item{}
	}

	post(t, map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "hi"})
	post(t, map[string]any{
		"hook_event_name": "PostToolUse",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"tool_response":   map[string]any{"stdout": "done\n"},
	})
	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d (%s)", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	first := find(t, tl)
	if first.Status != "ok" || !strings.Contains(first.Result, "done") {
		t.Fatalf("card after PostToolUse = %+v", first)
	}

	post(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"tool_input":      map[string]any{"command": "echo done"},
	})
	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d (%s)", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	late := find(t, tl)
	if late.Status != "ok" || !strings.Contains(late.Result, "done") {
		t.Fatalf("late PreToolUse downgraded the card: %+v", late)
	}
	if len(late.Input) == 0 {
		t.Fatal("late PreToolUse did not merge the input")
	}
}

// TestHookEndpointCapsLiveTimeline keeps a long-lived Session's memory and
// Timeline payload bounded: only the newest 200 live items survive.
func TestHookEndpointCapsLiveTimeline(t *testing.T) {
	const cap = 200 // DESIGN §8: liveItems keeps the newest 200 per Session.
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	path := hookPath(sess)
	total := cap + 5
	for i := 0; i < total; i++ {
		resp, data := env.req(t, http.MethodPost, path, hookBody(t, map[string]any{
			"hook_event_name": "UserPromptSubmit",
			"prompt":          fmt.Sprintf("p%d", i),
		}))
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("hook %d = %d (%s), want 204", i, resp.StatusCode, data)
		}
	}

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d (%s)", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if len(tl.LiveItems) != cap {
		t.Fatalf("live items = %d, want capped at %d", len(tl.LiveItems), cap)
	}
	if first := tl.LiveItems[0].Text; first != "p5" {
		t.Fatalf("oldest kept item = %q, want p5", first)
	}
	if last := tl.LiveItems[len(tl.LiveItems)-1].Text; last != fmt.Sprintf("p%d", total-1) {
		t.Fatalf("newest item = %q", last)
	}
}

func TestLoopbackRemote(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:4281":  true,
		"[::1]:4281":      true,
		"100.64.0.1:4281": false,
		"192.0.2.1:4281":  false,
		"not-an-address":  false,
		"":                false,
		"127.0.0.1":       false,
	}
	for addr, want := range cases {
		if got := loopbackRemote(addr); got != want {
			t.Errorf("loopbackRemote(%q) = %v, want %v", addr, got, want)
		}
	}
}
