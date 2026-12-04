package session

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/shell"
)

func skipWithoutTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux 不可用，跳过会话生命周期测试")
	}
}

func waitExited(t *testing.T, s *Session) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if s.hasExited() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("会话没有在时限内退出")
}

func ringContents(s *Session) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.ring.Snapshot())
}

// TestExitRecordsCodeAndFinalScreen checks the exit detection a Restart builds
// on: the pane's exit code is recorded, the state becomes exited, and the last
// screen stays available for Replay.
func TestExitRecordsCodeAndFinalScreen(t *testing.T) {
	skipWithoutTmux(t)
	m, logger := newTestManagerPaneAt(t, t.TempDir(), func(*Session) string {
		return "exec /bin/sh -c " + shell.Quote("sleep 0.3; printf 'BYE'; exit 3")
	})
	s, err := m.Create(context.Background(), "leaver", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	waitExited(t, s)

	meta := s.Meta()
	if meta.ExitCode == nil || *meta.ExitCode != 3 {
		t.Fatalf("exit code = %v, want 3", meta.ExitCode)
	}
	if meta.ExitedAt.IsZero() {
		t.Fatal("exitedAt was not recorded")
	}
	if state := s.Info().State; state != StateExited {
		t.Fatalf("state = %q, want exited", state)
	}
	if got := ringContents(s); !strings.Contains(got, "BYE") {
		t.Fatalf("Replay = %q, want the final screen", got)
	}
	logger.noErrors(t)
}

// TestRestartResumeKeepsConversationID restarts twice: the first time resuming
// the same conversation, the second time starting a new one. The pane command
// recorded at each start shows the flag and the ID that reached it.
func TestRestartResumeKeepsConversationID(t *testing.T) {
	skipWithoutTmux(t)
	type paneCall struct {
		id     string
		resume bool
	}
	var mu sync.Mutex
	var calls []paneCall

	m, logger := newTestManagerPaneAt(t, t.TempDir(), func(s *Session) string {
		s.mu.Lock()
		resume := s.resume
		s.mu.Unlock()
		mu.Lock()
		calls = append(calls, paneCall{id: s.Meta().ClaudeSessionID, resume: resume})
		mu.Unlock()
		return "exec sleep 0.2"
	})

	ctx := context.Background()
	s, err := m.Create(ctx, "resumer", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	firstID := s.Meta().ClaudeSessionID
	original := s.Meta()
	waitExited(t, s)

	if err := m.Restart(ctx, s.Meta().ID, true); err != nil {
		t.Fatalf("restart with resume: %v", err)
	}
	meta := s.Meta()
	if meta.ClaudeSessionID != firstID {
		t.Fatalf("resume changed the Claude Session ID: %q -> %q", firstID, meta.ClaudeSessionID)
	}
	if meta.ExitCode != nil || !meta.ExitedAt.IsZero() {
		t.Fatalf("restart kept the exit record: code=%v exitedAt=%v", meta.ExitCode, meta.ExitedAt)
	}
	if meta.Name != original.Name || meta.Cwd != original.Cwd || meta.ID != original.ID {
		t.Fatalf("restart changed identity: %+v vs %+v", meta, original)
	}
	if state := s.Info().State; state != StateRunning {
		t.Fatalf("state after restart = %q, want running", state)
	}
	if got := ringContents(s); got != "" {
		t.Fatalf("Replay after restart = %q, want a fresh buffer", got)
	}
	waitExited(t, s)

	if err := m.Restart(ctx, s.Meta().ID, false); err != nil {
		t.Fatalf("restart with a new conversation: %v", err)
	}
	newID := s.Meta().ClaudeSessionID
	if newID == firstID {
		t.Fatalf("new conversation kept the old Claude Session ID %q", firstID)
	}
	waitExited(t, s)

	mu.Lock()
	defer mu.Unlock()
	want := []paneCall{
		{id: firstID, resume: false},
		{id: firstID, resume: true},
		{id: newID, resume: false},
	}
	if len(calls) != len(want) {
		t.Fatalf("pane command calls = %+v, want %+v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("pane call %d = %+v, want %+v", i, calls[i], want[i])
		}
	}

	// The new Claude Session ID is what a restarted service reads back.
	persisted, err := os.ReadFile(m.metaPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(persisted), newID) {
		t.Fatalf("sessions.json does not contain %q", newID)
	}
	logger.noErrors(t)
}

func TestRestartRejectsRunningAndMissing(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	s, err := m.Create(ctx, "busy", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })

	if err := m.Restart(ctx, s.Meta().ID, true); !errors.Is(err, ErrNotExited) {
		t.Fatalf("restart of a running Session = %v, want ErrNotExited", err)
	}
	if err := m.Restart(ctx, "missing", true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("restart of a missing Session = %v, want ErrNotFound", err)
	}
}
