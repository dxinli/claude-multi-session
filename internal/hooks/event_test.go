package hooks

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseReadsTheRealtimePayloadFields(t *testing.T) {
	body, _ := json.Marshal(map[string]any{
		"session_id":      "claude-session",
		"cwd":             "/work/app",
		"hook_event_name": "PreToolUse",
		"tool_name":       "Bash",
		"tool_use_id":     "toolu_1",
		"tool_input":      map[string]any{"command": "go test ./..."},
	})
	ev, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != "PreToolUse" || ev.SessionID != "claude-session" || ev.CWD != "/work/app" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.ToolName != "Bash" || ev.ToolUseID != "toolu_1" {
		t.Fatalf("tool = %+v", ev)
	}
	var input struct{ Command string }
	if err := json.Unmarshal(ev.ToolInput, &input); err != nil || input.Command != "go test ./..." {
		t.Fatalf("tool_input = %s (%v)", ev.ToolInput, err)
	}
}

// TestParseReadsPermissionRequestFields pins the payload this service turns
// into an approval card. PermissionRequest has no tool_use_id, and the card
// needs the tool input, the suggestions and the permission mode.
func TestParseReadsPermissionRequestFields(t *testing.T) {
	body := json.RawMessage(`{
		"session_id": "claude-session",
		"cwd": "/work/app",
		"hook_event_name": "PermissionRequest",
		"permission_mode": "default",
		"tool_name": "Bash",
		"tool_input": {"command": "rm -rf build"},
		"permission_suggestions": [{"type":"addRules","rules":["Bash(rm -rf build)"]}]
	}`)
	ev, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Kind != "PermissionRequest" || ev.SessionID != "claude-session" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.PermissionMode != "default" {
		t.Fatalf("permission_mode = %q, want default", ev.PermissionMode)
	}
	if ev.ToolUseID != "" {
		t.Fatalf("PermissionRequest gained a tool_use_id: %q", ev.ToolUseID)
	}
	var suggestions []map[string]any
	if err := json.Unmarshal(ev.PermissionSuggestions, &suggestions); err != nil || len(suggestions) != 1 {
		t.Fatalf("permission_suggestions = %s (%v)", ev.PermissionSuggestions, err)
	}
}

func TestParseRejectsMalformedAndIncompletePayloads(t *testing.T) {
	if _, err := Parse([]byte(`{"hook_event_name":`)); err == nil {
		t.Fatal("malformed JSON was accepted")
	}
	if _, err := Parse([]byte(`{"tool_name":"Bash"}`)); err != ErrInvalidEvent {
		t.Fatalf("missing hook_event_name error = %v, want ErrInvalidEvent", err)
	}
}

func TestResultTextMirrorsTheTranscriptShape(t *testing.T) {
	cases := []struct {
		name string
		ev   Event
		want string
	}{
		{
			name: "string response",
			ev:   Event{Kind: "PostToolUse", ToolResponse: json.RawMessage(`"plain result"`)},
			want: "plain result",
		},
		{
			name: "bash stdout and stderr",
			ev: Event{Kind: "PostToolUse", ToolName: "Bash",
				ToolResponse: json.RawMessage(`{"stdout":"ok\n","stderr":"warn\n"}`)},
			want: "ok\n\n[stderr]\nwarn\n",
		},
		{
			name: "failure error",
			ev:   Event{Kind: "PostToolUseFailure", Error: "command failed"},
			want: "command failed",
		},
		{
			name: "interrupt",
			ev:   Event{Kind: "PostToolUse", IsInterrupt: true, ToolResponse: json.RawMessage(`{"stdout":"partial"}`)},
			want: "partial\n[已中断]",
		},
		{
			name: "structured response",
			ev:   Event{Kind: "PostToolUse", ToolResponse: json.RawMessage(`{"filePath":"/work/a.go","changed":1}`)},
			want: "{\n  \"changed\": 1,\n  \"filePath\": \"/work/a.go\"\n}",
		},
	}
	for _, c := range cases {
		got, _ := c.ev.ResultText()
		if got != c.want {
			t.Errorf("%s: ResultText = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestResultTextCapsLargeOutput(t *testing.T) {
	big := strings.Repeat("x", MaxResultBytes+100)
	got, truncated := (Event{Kind: "PostToolUse", ToolResponse: json.RawMessage(`"` + big + `"`)}).ResultText()
	if !truncated {
		t.Fatal("large result was not marked truncated")
	}
	if len(got) >= len(big) || !strings.HasSuffix(got, "\n…（内容已截断）") {
		t.Fatalf("capped result length = %d, suffix = %q", len(got), got[len(got)-20:])
	}
}
