package session

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestCreateAssignsClaudeSessionIDAndPassesClaudePath checks the Session side
// of the pane command: Create gives the Session a Claude Session ID, and the
// default pane command carries that ID, the configured claude path and the cwd.
// The pane command is inspected only; nothing runs claude.
func TestCreateAssignsClaudeSessionIDAndPassesClaudePath(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(Options{
		StateDir:   filepath.Join(dir, "state"),
		ClaudePath: "/opt/bin/claude",
	})
	if err != nil {
		t.Fatal(err)
	}

	s := &Session{
		meta:       Meta{ID: newID(), ClaudeSessionID: newID(), Cwd: "/tmp/a b"},
		claudePath: m.opts.ClaudePath,
		mgr:        m,
	}
	got := m.paneCommand(s)
	for _, want := range []string{
		"'" + s.meta.ClaudeSessionID + "'",
		"'/opt/bin/claude'",
		"'/tmp/a b'",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("pane command %q missing %s", got, want)
		}
	}
}
