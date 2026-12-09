package session

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestCloseRecordsRecentlyClosed checks the explicit close path: tmux is
// killed and the Session disappears, but a record survives for reopening.
func TestCloseRecordsRecentlyClosed(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	cwd := t.TempDir()
	s, err := m.Create(ctx, "manual", cwd)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id, name, claudeID := s.Meta().ID, s.Meta().Name, s.Meta().ClaudeSessionID
	if err := m.Close(ctx, id); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, ok := m.Get(id); ok {
		t.Fatal("closed Session is still listed")
	}
	closed := m.Closed()
	if len(closed) != 1 {
		t.Fatalf("closed records = %d, want 1", len(closed))
	}
	c := closed[0]
	if c.ID != id || c.Name != name || c.Cwd != cwd || c.ClaudeSessionID != claudeID || c.Adopted {
		t.Fatalf("closed record = %+v, want the Session's metadata", c)
	}
	if c.ClosedAt.IsZero() {
		t.Fatal("closed record has no ClosedAt")
	}

	// The record is persisted, so a restarted service still offers it.
	reloaded, _ := newTestManagerAt(t, parentOfStateDir(m))
	if got := reloaded.Closed(); len(got) != 1 || got[0].ID != id {
		t.Fatalf("reloaded closed = %+v, want the closed Session", got)
	}
}

// TestReopenClosedResumesConversation checks that reopening a closed record
// with a known conversation creates a managed Session that continues it.
func TestReopenClosedResumesConversation(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	s, err := m.Create(ctx, "manual", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	old := s.Meta()
	if err := m.Close(ctx, old.ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	again, err := m.ReopenClosed(ctx, old.ID)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), again.Meta().ID) })
	if again.Meta().ID == old.ID {
		t.Fatal("reopen reused the old Session ID")
	}
	if got := again.Meta().ClaudeSessionID; got != old.ClaudeSessionID {
		t.Fatalf("resumed Claude Session ID = %q, want %q", got, old.ClaudeSessionID)
	}
	if got := again.Meta().Name; got != old.Name {
		t.Fatalf("reopened name = %q, want %q", got, old.Name)
	}
	if len(m.Closed()) != 0 {
		t.Fatalf("closed list = %+v, want empty after reopen", m.Closed())
	}
	// A second reopen of the same record is a 404-style miss.
	if _, err := m.ReopenClosed(ctx, old.ID); !errors.Is(err, ErrClosedNotFound) {
		t.Fatalf("second reopen = %v, want ErrClosedNotFound", err)
	}
}

// TestReopenClosedWithoutConversationStartsNew checks an adopted or ID-less
// record: reopening creates a fresh conversation rather than resuming.
func TestReopenClosedWithoutConversationStartsNew(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	m.mu.Lock()
	m.closed["gone"] = ClosedInfo{ID: "gone", Name: "orphan", Cwd: t.TempDir(), Adopted: true, ClosedAt: time.Now()}
	m.persistClosedLocked()
	m.mu.Unlock()
	s, err := m.ReopenClosed(ctx, "gone")
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })
	if s.Meta().ClaudeSessionID == "" {
		t.Fatal("new-conversation reopen did not assign a Claude Session ID")
	}
}

// TestPruneClosedDropsOldRecords checks the seven-day retention.
func TestPruneClosedDropsOldRecords(t *testing.T) {
	m, _ := newTestManager(t)
	now := time.Now()
	m.mu.Lock()
	m.closed["old"] = ClosedInfo{ID: "old", Name: "old", ClosedAt: now.Add(-8 * 24 * time.Hour)}
	m.closed["edge"] = ClosedInfo{ID: "edge", Name: "edge", ClosedAt: now.Add(-7*24*time.Hour + time.Second)}
	m.closed["fresh"] = ClosedInfo{ID: "fresh", Name: "fresh", ClosedAt: now.Add(-time.Hour)}
	m.mu.Unlock()

	m.prune(now)
	got := map[string]bool{}
	for _, c := range m.Closed() {
		got[c.ID] = true
	}
	if got["old"] {
		t.Fatal("record older than seven days was kept")
	}
	if !got["edge"] || !got["fresh"] {
		t.Fatalf("recent records were pruned: %+v", got)
	}
}

// TestDeleteClosed checks permanent removal.
func TestDeleteClosed(t *testing.T) {
	m, _ := newTestManager(t)
	m.mu.Lock()
	m.closed["x"] = ClosedInfo{ID: "x", Name: "x", ClosedAt: time.Now()}
	m.mu.Unlock()
	if err := m.DeleteClosed("x"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(m.Closed()) != 0 {
		t.Fatal("deleted record is still listed")
	}
	if err := m.DeleteClosed("x"); !errors.Is(err, ErrClosedNotFound) {
		t.Fatalf("second delete = %v, want ErrClosedNotFound", err)
	}
}
