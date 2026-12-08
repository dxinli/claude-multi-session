package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFixturePayloadsMatchTheDocumentedSchema keeps the realistic payloads in
// testdata parsing with the fields the event handlers rely on. They are also
// the reference for the event shapes used in manual verification.
func TestFixturePayloadsMatchTheDocumentedSchema(t *testing.T) {
	cases := []struct {
		file string
		kind string
		// check runs after Parse; it asserts the fields this service consumes.
		check func(*testing.T, Event)
	}{
		{"session_start.json", "SessionStart", func(t *testing.T, ev Event) {
			if ev.Source != "startup" || ev.CWD != "/work/app" {
				t.Fatalf("SessionStart = %+v", ev)
			}
		}},
		{"user_prompt_submit.json", "UserPromptSubmit", func(t *testing.T, ev Event) {
			if ev.Prompt != "请检查构建" {
				t.Fatalf("prompt = %q", ev.Prompt)
			}
		}},
		{"pre_tool_use.json", "PreToolUse", func(t *testing.T, ev Event) {
			if ev.ToolName != "Bash" || ev.ToolUseID != "toolu_bash" {
				t.Fatalf("PreToolUse = %+v", ev)
			}
			var input struct{ Command string }
			if err := json.Unmarshal(ev.ToolInput, &input); err != nil || input.Command != "go test ./..." {
				t.Fatalf("tool_input = %s (%v)", ev.ToolInput, err)
			}
		}},
		{"post_tool_use.json", "PostToolUse", func(t *testing.T, ev Event) {
			if ev.ToolUseID != "toolu_bash" || ev.DurationMS == nil || *ev.DurationMS != 1234 {
				t.Fatalf("PostToolUse = %+v", ev)
			}
			text, truncated := ev.ResultText()
			if truncated || !strings.Contains(text, "ok  github.com/dxinli") {
				t.Fatalf("result = %q (truncated=%v)", text, truncated)
			}
		}},
		{"permission_request.json", "PermissionRequest", func(t *testing.T, ev Event) {
			// This event has no tool_use_id; the card ID is derived from the
			// session, tool name and input.
			if ev.ToolUseID != "" {
				t.Fatalf("PermissionRequest has a tool_use_id: %q", ev.ToolUseID)
			}
			if ev.ToolName != "Bash" || ev.PermissionMode != "default" {
				t.Fatalf("PermissionRequest = %+v", ev)
			}
			var input struct{ Command string }
			if err := json.Unmarshal(ev.ToolInput, &input); err != nil || input.Command != "go test ./..." {
				t.Fatalf("tool_input = %s (%v)", ev.ToolInput, err)
			}
			var suggestions []struct {
				Type  string   `json:"type"`
				Rules []string `json:"rules"`
			}
			if err := json.Unmarshal(ev.PermissionSuggestions, &suggestions); err != nil ||
				len(suggestions) != 1 || len(suggestions[0].Rules) != 1 {
				t.Fatalf("permission_suggestions = %s (%v)", ev.PermissionSuggestions, err)
			}
		}},
		{"post_tool_use_failure.json", "PostToolUseFailure", func(t *testing.T, ev Event) {
			if ev.Error == "" {
				t.Fatal("failure payload lost the error")
			}
			if text, _ := ev.ResultText(); text != "command exited with status 1" {
				t.Fatalf("failure result = %q", text)
			}
		}},
		{"stop.json", "Stop", func(t *testing.T, ev Event) {
			if ev.StopHookActive {
				t.Fatal("stop_hook_active = true in the fixture")
			}
		}},
		{"subagent_stop.json", "SubagentStop", func(t *testing.T, ev Event) {
			if ev.AgentID != "agent-1" || ev.AgentType != "Explore" {
				t.Fatalf("SubagentStop = %+v", ev)
			}
		}},
		{"session_end.json", "SessionEnd", func(t *testing.T, ev Event) {
			if ev.Reason != "exit" {
				t.Fatalf("reason = %q", ev.Reason)
			}
		}},
	}
	for _, c := range cases {
		data, err := os.ReadFile(filepath.Join("testdata", c.file))
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
			continue
		}
		ev, err := Parse(data)
		if err != nil {
			t.Errorf("%s: %v", c.file, err)
			continue
		}
		if ev.Kind != c.kind {
			t.Errorf("%s: kind = %q, want %q", c.file, ev.Kind, c.kind)
			continue
		}
		c.check(t, ev)
	}
}
