package session

import "testing"

func TestSessionIDFromCmdline(t *testing.T) {
	const id = "8ffcb225-4c51-45a7-a11f-73233583228a"
	cases := []struct {
		name string
		argv []string
		want string
	}{
		{"session-id", []string{"claude", "--session-id", id, "--settings", "/tmp/s.json"}, id},
		{"resume", []string{"claude", "--resume", id}, id},
		{"short resume", []string{"claude", "-r", id}, id},
		{"joined session-id", []string{"claude", "--session-id=" + id}, id},
		{"inside shell word", []string{"bash", "-lic", "exec claude --session-id " + id}, id},
		{"unrelated uuid", []string{"claude", "--session-id", "not-a-uuid"}, ""},
		{"no flag", []string{"claude", "--model", "opus"}, ""},
		{"empty", nil, ""},
	}
	for _, c := range cases {
		if got := sessionIDFromCmdline(c.argv); got != c.want {
			t.Errorf("%s: sessionIDFromCmdline(%q) = %q, want %q", c.name, c.argv, got, c.want)
		}
	}
}

func TestClaudeSessionIDFromProcessMissingPID(t *testing.T) {
	if got := claudeSessionIDFromProcess(0); got != "" {
		t.Fatalf("claudeSessionIDFromProcess(0) = %q, want empty", got)
	}
	if got := claudeSessionIDFromProcess(1 << 30); got != "" {
		t.Fatalf("claudeSessionIDFromProcess(missing) = %q, want empty", got)
	}
}
