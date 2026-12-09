package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/dxinli/claude-multi-session/internal/session"
)

func (e *testEnv) dialEvents(t *testing.T, filter string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	target := "ws" + "://" + e.host() + "/api/events"
	if filter != "" {
		target += "?session=" + url.QueryEscape(filter)
	}
	conn, _, err := websocket.Dial(ctx, target, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": []string{e.cookie}},
	})
	if err != nil {
		t.Fatalf("dial events: %v", err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func (e *testEnv) host() string {
	return e.srvURL[len("http://"):]
}

func readHookFrame(t *testing.T, conn *websocket.Conn) hookFrame {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read event frame: %v", err)
	}
	var frame hookFrame
	if err := json.Unmarshal(data, &frame); err != nil {
		t.Fatalf("decode event frame %q: %v", data, err)
	}
	return frame
}

// TestEventsBroadcastsHookFrames checks the realtime path: each hook call
// reaches the page as a hook frame carrying the Session ID, the resulting
// Activity and Claude's own event payload.
func TestEventsBroadcastsHookFrames(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	path := hookPath(sess)
	claudeID := sess.Meta().ClaudeSessionID
	conn := env.dialEvents(t, sess.Meta().ID)

	post := func(t *testing.T, payload map[string]any) {
		t.Helper()
		payload["session_id"] = claudeID
		resp, data := env.req(t, http.MethodPost, path, hookBody(t, payload))
		if resp.StatusCode != http.StatusNoContent {
			t.Fatalf("hook = %d (%s), want 204", resp.StatusCode, data)
		}
	}

	post(t, map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "检查构建"})
	frame := readHookFrame(t, conn)
	if frame.Type != "hook" || frame.SessionID != sess.Meta().ID ||
		frame.Activity != session.ActivityRunning || frame.Event.Kind != "UserPromptSubmit" ||
		frame.Event.Prompt != "检查构建" {
		t.Fatalf("prompt frame = %+v", frame)
	}

	post(t, map[string]any{
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"tool_input":      map[string]any{"command": "echo hi"},
	})
	frame = readHookFrame(t, conn)
	if frame.Event.Kind != "PreToolUse" || frame.Event.ToolName != "Bash" ||
		frame.Event.ToolUseID != "toolu_1" || frame.Activity != session.ActivityRunning {
		t.Fatalf("tool frame = %+v", frame)
	}

	post(t, map[string]any{"hook_event_name": "Stop"})
	frame = readHookFrame(t, conn)
	if frame.Event.Kind != "Stop" || frame.Activity != session.ActivityDone {
		t.Fatalf("stop frame = %+v", frame)
	}
}

// TestEventsSocketRequiresAuthAndSameOrigin keeps the page stream behind the
// same boundary as the terminal WebSocket.
func TestEventsSocketRequiresAuthAndSameOrigin(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	target := "ws" + "://" + env.host() + "/api/events"

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, target, nil)
	if err == nil {
		t.Fatal("unauthenticated events dial succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %v, want 401", resp)
	}

	_, resp, err = websocket.Dial(ctx, target+"?session="+sess.Meta().ID, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Cookie": []string{env.cookie},
			"Origin": []string{"http://evil.example"},
		},
	})
	if err == nil {
		t.Fatal("cross-origin events dial succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status = %v, want 403", resp)
	}

	_, resp, err = websocket.Dial(ctx, target+"?session=missing", &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": []string{env.cookie}},
	})
	if err == nil {
		t.Fatal("events dial with an unknown Session filter succeeded")
	}
	if resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown filter status = %v, want 404", resp)
	}
}

// TestEventsSessionFilter checks that a filtered subscriber only sees its own
// Session's events.
func TestEventsSessionFilter(t *testing.T) {
	env := newTestEnv(t)
	a := createHookSession(t, env)
	b := createHookSession(t, env)

	connA := env.dialEvents(t, a.Meta().ID)

	resp, data := env.req(t, http.MethodPost, hookPath(b),
		hookBody(t, map[string]any{"hook_event_name": "Stop"}))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("hook for B = %d (%s)", resp.StatusCode, data)
	}
	resp, data = env.req(t, http.MethodPost, hookPath(a),
		hookBody(t, map[string]any{"hook_event_name": "UserPromptSubmit", "prompt": "A"}))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("hook for A = %d (%s)", resp.StatusCode, data)
	}

	frame := readHookFrame(t, connA)
	if frame.SessionID != a.Meta().ID || frame.Event.Kind != "UserPromptSubmit" {
		t.Fatalf("filtered frame = %+v, want only A's event", frame)
	}
}
