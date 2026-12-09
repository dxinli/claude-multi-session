package hooks

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

// MaxResultBytes caps the tool result carried by a live event, matching the
// Transcript Tool Card limit so a hook cannot bloat the Timeline response.
const MaxResultBytes = 32 * 1024

// Event is the subset of the Claude Code hook payload this service consumes.
// The JSON tags are Claude's field names: the hub forwards the event as-is, so
// the browser reads the same shape the hook sent.
type Event struct {
	Kind      string `json:"hook_event_name"`
	SessionID string `json:"session_id,omitempty"`
	CWD       string `json:"cwd,omitempty"`
	Source    string `json:"source,omitempty"`

	Prompt string `json:"prompt,omitempty"`

	ToolName     string          `json:"tool_name,omitempty"`
	ToolInput    json.RawMessage `json:"tool_input,omitempty"`
	ToolUseID    string          `json:"tool_use_id,omitempty"`
	ToolResponse json.RawMessage `json:"tool_response,omitempty"`
	Error        string          `json:"error,omitempty"`
	IsInterrupt  bool            `json:"is_interrupt,omitempty"`
	DurationMS   *int            `json:"duration_ms,omitempty"`

	// PermissionRequest has no tool_use_id; the approval card is built from the
	// tool, its input and these permission fields.
	PermissionMode        string          `json:"permission_mode,omitempty"`
	PermissionSuggestions json.RawMessage `json:"permission_suggestions,omitempty"`

	Reason         string `json:"reason,omitempty"`
	StopHookActive bool   `json:"stop_hook_active,omitempty"`
	AgentID        string `json:"agent_id,omitempty"`
	AgentType      string `json:"agent_type,omitempty"`
}

// ErrInvalidEvent means the body is JSON but not a hook payload.
var ErrInvalidEvent = errors.New("hook payload 缺少 hook_event_name")

// Parse decodes a hook payload. Malformed JSON is returned as the decoder's
// error; an object without hook_event_name is ErrInvalidEvent.
func Parse(body []byte) (Event, error) {
	var ev Event
	if err := json.Unmarshal(body, &ev); err != nil {
		return Event{}, err
	}
	if strings.TrimSpace(ev.Kind) == "" {
		return Event{}, ErrInvalidEvent
	}
	return ev, nil
}

// ResultText renders the tool response for a live Tool Card. It mirrors the
// Transcript contract: Bash stdout/stderr are shown plainly, an interrupt is
// marked, other responses are pretty-printed JSON, and the text is capped at
// MaxResultBytes. The bool reports whether truncation happened.
func (e Event) ResultText() (string, bool) {
	raw := e.ToolResponse
	if e.Kind == "PostToolUseFailure" && e.Error != "" {
		raw, _ = json.Marshal(e.Error)
	}
	text := responseText(raw)
	if e.IsInterrupt {
		if text != "" {
			text += "\n"
		}
		text += "[已中断]"
	}
	return capText(text, MaxResultBytes)
}

func responseText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var bash struct {
		Stdout      string `json:"stdout"`
		Stderr      string `json:"stderr"`
		Interrupted bool   `json:"interrupted"`
	}
	if json.Unmarshal(raw, &bash) == nil &&
		(bash.Stdout != "" || bash.Stderr != "" || bash.Interrupted) {
		var parts []string
		if bash.Stdout != "" {
			parts = append(parts, bash.Stdout)
		}
		if bash.Stderr != "" {
			parts = append(parts, "[stderr]\n"+bash.Stderr)
		}
		if bash.Interrupted {
			parts = append(parts, "[已中断]")
		}
		return strings.Join(parts, "\n")
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func capText(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…（内容已截断）", true
}
