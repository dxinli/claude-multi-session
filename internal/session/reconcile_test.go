package session

import (
	"context"
	"errors"
	"github.com/dxinli/claude-multi-session/internal/tmux"
	"strings"
	"testing"
	"time"
)

// startStubSession creates a tmux session the way the service does: a pane
// running cat under dir, with the service's session options so remain-on-exit
// keeps a dead pane.
func startStubSession(t *testing.T, runner *tmux.Runner, name, dir string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := runner.NewSession(ctx, name, dir, "exec cat", 80, 24); err != nil {
		t.Fatal(err)
	}
	if err := runner.SetSessionOptions(ctx, name); err != nil {
		t.Fatal(err)
	}
}

// TestReconcileReconnectsLiveSession checks the restart path for a Session whose
// tmux session survived: after Reconcile the state is running again and Replay
// holds the pane's screen, refilled from capture-pane.
func TestReconcileReconnectsLiveSession(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)

	m, _ := newTestManagerOn(t, dir, runner)
	s, err := m.Create(context.Background(), "survivor", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	meta := s.Meta()
	// Give the pane a screen capture-pane can return.
	writeInput(t, s, "hello\r")
	waitUntil(t, 10*time.Second, func() bool { return ringContents(s) != "" })
	m.Shutdown()
	if !runner.HasSession(context.Background(), s.TmuxName()) {
		t.Fatal("shutdown killed the tmux session")
	}

	reloaded, logger := newTestManagerOn(t, dir, runner)
	if err := reloaded.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	got, ok := reloaded.Get(meta.ID)
	if !ok {
		t.Fatal("Reconcile dropped a live Session")
	}
	if state := got.Info().State; state != StateRunning {
		t.Fatalf("state after reconnect = %q, want running", state)
	}
	if replay := ringContents(got); !strings.Contains(replay, "hello") {
		t.Fatalf("Replay after reconnect = %q, want the pane screen from capture-pane", replay)
	}
	if got.Meta().ExitCode != nil {
		t.Fatalf("reconnected Session kept exit code %v", *got.Meta().ExitCode)
	}

	if err := reloaded.Close(context.Background(), meta.ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	logger.noErrors(t)
}

// TestReconcileMarksMissingSessionExited checks that a Session whose tmux
// session is gone comes back exited with exit code -1.
func TestReconcileMarksMissingSessionExited(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)

	m, _ := newTestManagerOn(t, dir, runner)
	s := addSession(t, m, "vanished", "/srv/vanished", false, time.Now())
	id := s.Meta().ID
	// No tmux session was ever created for it, and none is now.
	m.Shutdown()

	reloaded, logger := newTestManagerOn(t, dir, runner)
	if err := reloaded.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	got, ok := reloaded.Get(id)
	if !ok {
		t.Fatal("Reconcile dropped the Session instead of marking it exited")
	}
	if state := got.Info().State; state != StateExited {
		t.Fatalf("state = %q, want exited", state)
	}
	if code := got.Meta().ExitCode; code == nil || *code != -1 {
		t.Fatalf("exit code = %v, want -1", code)
	}
	logger.noErrors(t)
}

// TestReconcileMarksDeadPaneExited checks a pane that exited while the service
// was down: the pane's exit code is recorded and the tombstone tmux session is
// killed.
func TestReconcileMarksDeadPaneExited(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)

	m, _ := newTestManagerOn(t, dir, runner)
	s := addSession(t, m, "dead", "/srv/dead", false, time.Now())
	meta := s.Meta()
	name := s.TmuxName()
	startStubSession(t, runner, name, "/srv")
	// Ctrl-D ends cat with exit code 0; remain-on-exit keeps the dead pane.
	runTmux(t, m, "send-keys", "-t", name, "-l", "\x04")
	waitUntil(t, 10*time.Second, func() bool {
		dead, _, ok, err := runner.PaneDead(context.Background(), name)
		return err == nil && ok && dead
	})
	m.Shutdown()

	reloaded, logger := newTestManagerOn(t, dir, runner)
	if err := reloaded.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	got, ok := reloaded.Get(meta.ID)
	if !ok {
		t.Fatal("Reconcile dropped the Session")
	}
	if state := got.Info().State; state != StateExited {
		t.Fatalf("state = %q, want exited", state)
	}
	if code := got.Meta().ExitCode; code == nil || *code != 0 {
		t.Fatalf("exit code = %v, want the pane's 0", code)
	}
	if runner.HasSession(context.Background(), name) {
		t.Fatalf("dead pane's tmux session %s still exists", name)
	}
	logger.noErrors(t)
}

// TestReconcileAdoptsOrphan checks a cms_* tmux session without metadata: it is
// adopted, named after its pane's directory, and a second restart keeps the same
// Session instead of adopting it again.
func TestReconcileAdoptsOrphan(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)
	cwd := t.TempDir()
	orphan := "cms_" + newID()
	startStubSession(t, runner, orphan, cwd)

	m, _ := newTestManagerOn(t, dir, runner)
	// The orphan's directory name is taken, so the adopted name gets a suffix.
	if _, err := m.Create(context.Background(), dirName(cwd), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}

	adopted := sessionWithTmuxName(t, m, orphan)
	if adopted == nil {
		t.Fatal("orphan tmux session was not adopted")
	}
	if got, want := adopted.Meta().Name, dirName(cwd)+"-2"; got != want {
		t.Fatalf("adopted name = %q, want %q", got, want)
	}
	if got := adopted.Meta().Cwd; got != cwd {
		t.Fatalf("adopted cwd = %q, want %q", got, cwd)
	}
	if state := adopted.Info().State; state != StateRunning {
		t.Fatalf("adopted state = %q, want running", state)
	}
	id := adopted.Meta().ID

	m.Shutdown()
	again, logger := newTestManagerOn(t, dir, runner)
	if err := again.Reconcile(context.Background()); err != nil {
		t.Fatalf("second reconcile: %v", err)
	}
	count := 0
	for _, info := range again.List() {
		if s, _ := again.Get(info.ID); s != nil && s.TmuxName() == orphan {
			count++
			if s.Meta().ID != id {
				t.Fatalf("adopted Session changed ID: %q -> %q", id, s.Meta().ID)
			}
		}
	}
	if count != 1 {
		t.Fatalf("adopted Sessions for %s = %d, want 1", orphan, count)
	}
	again.Shutdown()
	logger.noErrors(t)
}

// TestReconcileAdoptsOrphanWithRecoveredSessionID checks that an orphan whose
// pane command still carries --session-id is adopted with that ID: its
// Timeline becomes readable and it no longer counts as conversation-less.
func TestReconcileAdoptsOrphanWithRecoveredSessionID(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)
	cwd := t.TempDir()
	orphan := "cms_" + newID()
	startStubSession(t, runner, orphan, cwd)
	wantID := newID()
	logger := &stubLogger{}
	m, err := NewManager(Options{
		Runner:               runner,
		StateDir:             dir + "/state",
		Logger:               logger,
		PaneCommand:          func(*Session) string { return "exec sleep 30" },
		SessionIDFromProcess: func(pid int) string { return wantID },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Shutdown)
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	adopted := sessionWithTmuxName(t, m, orphan)
	if adopted == nil {
		t.Fatal("orphan tmux session was not adopted")
	}
	if got := adopted.Meta().ClaudeSessionID; got != wantID {
		t.Fatalf("recovered Claude Session ID = %q, want %q", got, wantID)
	}
	if adopted.Info().Adopted {
		t.Fatal("adopted Session with a recovered ID still reports Adopted")
	}
	logger.noErrors(t)
}

// TestPruneRemovesOnlyOldExits checks the retention window: an exit older than
// seven days is removed and persisted, a recent exit and a running Session stay.
func TestPruneRemovesOnlyOldExits(t *testing.T) {
	m, _ := newTestManager(t)
	now := time.Now()
	old := addSession(t, m, "old", "/srv/old", true, now)
	old.markExitedWithTime(now.Add(-8 * 24 * time.Hour))
	recent := addSession(t, m, "recent", "/srv/recent", true, now)
	recent.markExitedWithTime(now.Add(-24 * time.Hour))
	running := addSession(t, m, "running", "/srv/running", false, now)

	if removed := m.prune(now); removed != 1 {
		t.Fatalf("pruned %d Sessions, want 1", removed)
	}
	if _, ok := m.Get(old.Meta().ID); ok {
		t.Fatal("Session exited 8 days ago is still listed")
	}
	if _, ok := m.Get(recent.Meta().ID); !ok {
		t.Fatal("recent exit was pruned")
	}
	if _, ok := m.Get(running.Meta().ID); !ok {
		t.Fatal("running Session was pruned")
	}

	// The removal is persisted, so a restarted service does not resurrect it.
	reloaded, _ := newTestManagerAt(t, parentOfStateDir(m))
	if _, ok := reloaded.Get(old.Meta().ID); ok {
		t.Fatal("pruned Session came back after reload")
	}
	if _, ok := reloaded.Get(recent.Meta().ID); !ok {
		t.Fatal("recent exit did not survive the reload")
	}
}

// TestPruneKeepsExitExactlySevenDaysOld checks the boundary: seven days minus a
// second stays, seven days stays, past that goes.
func TestPruneKeepsExitExactlySevenDaysOld(t *testing.T) {
	m, _ := newTestManager(t)
	now := time.Now()
	inside := addSession(t, m, "inside", "/srv/inside", true, now)
	inside.markExitedWithTime(now.Add(-7*24*time.Hour + time.Second))
	edge := addSession(t, m, "edge", "/srv/edge", true, now)
	edge.markExitedWithTime(now.Add(-7 * 24 * time.Hour))
	outside := addSession(t, m, "outside", "/srv/outside", true, now)
	outside.markExitedWithTime(now.Add(-7*24*time.Hour - time.Second))

	if removed := m.prune(now); removed != 2 {
		t.Fatalf("pruned %d Sessions, want 2", removed)
	}
	if _, ok := m.Get(inside.Meta().ID); !ok {
		t.Fatal("exit 7 days minus a second old was pruned")
	}
}

// TestReconcilePrunesOldExitsDuringStartup checks that a service start applies
// the retention window to the Sessions it loads.
func TestReconcilePrunesOldExitsDuringStartup(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)
	m, _ := newTestManagerOn(t, dir, runner)
	now := time.Now()
	old := addSession(t, m, "old", "/srv/old", true, now)
	old.markExitedWithTime(now.Add(-8 * 24 * time.Hour))
	recent := addSession(t, m, "recent", "/srv/recent", true, now)
	recent.markExitedWithTime(now.Add(-time.Hour))
	m.Shutdown()

	reloaded, logger := newTestManagerOn(t, dir, runner)
	if err := reloaded.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if _, ok := reloaded.Get(old.Meta().ID); ok {
		t.Fatal("Reconcile kept an exit older than the retention window")
	}
	if _, ok := reloaded.Get(recent.Meta().ID); !ok {
		t.Fatal("Reconcile pruned a recent exit")
	}
	logger.noErrors(t)
}

func sessionWithTmuxName(t *testing.T, m *Manager, name string) *Session {
	t.Helper()
	for _, info := range m.List() {
		s, ok := m.Get(info.ID)
		if ok && s.TmuxName() == name {
			return s
		}
	}
	return nil
}

// markExitedWithTime records an exit at a chosen time, for retention tests.
func (s *Session) markExitedWithTime(at time.Time) {
	code := 0
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exited = true
	s.meta.ExitedAt = at
	s.meta.ExitCode = &code
}

// TestReconcileAdoptsDeadOrphan checks an orphan whose pane already exited: it is
// adopted as exited with the pane's code, and its tmux session is killed.
func TestReconcileAdoptsDeadOrphan(t *testing.T) {
	skipWithoutTmux(t)
	dir := t.TempDir()
	runner := newTestRunner(t)
	cwd := t.TempDir()
	orphan := "cms_" + newID()
	startStubSession(t, runner, orphan, cwd)
	runTmux(t, &Manager{opts: Options{Runner: runner}}, "send-keys", "-t", orphan, "-l", "\x04")
	waitUntil(t, 10*time.Second, func() bool {
		dead, _, ok, err := runner.PaneDead(context.Background(), orphan)
		return err == nil && ok && dead
	})

	m, logger := newTestManagerOn(t, dir, runner)
	if err := m.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	adopted := sessionWithTmuxName(t, m, orphan)
	if adopted == nil {
		t.Fatal("dead orphan was not adopted")
	}
	if state := adopted.Info().State; state != StateExited {
		t.Fatalf("adopted state = %q, want exited", state)
	}
	if code := adopted.Meta().ExitCode; code == nil || *code != 0 {
		t.Fatalf("adopted exit code = %v, want 0", code)
	}
	if runner.HasSession(context.Background(), orphan) {
		t.Fatal("dead orphan tmux session was not killed")
	}
	logger.noErrors(t)
}

// TestMaintenancePrunesWhileRunning checks the periodic prune: a long-running
// service removes an exit older than the retention window without a restart.
func TestMaintenancePrunesWhileRunning(t *testing.T) {
	old := maintenanceInterval
	maintenanceInterval = 20 * time.Millisecond
	defer func() { maintenanceInterval = old }()

	m, _ := newTestManager(t)
	s := addSession(t, m, "ancient", "/srv/ancient", true, time.Now())
	s.markExitedWithTime(time.Now().Add(-8 * 24 * time.Hour))
	m.StartMaintenance()
	t.Cleanup(m.Shutdown)
	waitUntil(t, 5*time.Second, func() bool {
		_, ok := m.Get(s.Meta().ID)
		return !ok
	})
}

// TestRestartAdoptedCannotResume checks an Adopted Session: resume has no Claude
// Session ID to continue, while a new conversation starts one.
func TestRestartAdoptedCannotResume(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	s := addSession(t, m, "orphaned", "/srv/orphaned", true, time.Now())
	s.markExitedWithTime(time.Now())
	s.mu.Lock()
	s.meta.ClaudeSessionID = ""
	s.mu.Unlock()

	if err := m.Restart(ctx, s.Meta().ID, true); !errors.Is(err, ErrNoConversation) {
		t.Fatalf("resume restart of an adopted Session = %v, want ErrNoConversation", err)
	}
	if err := m.Restart(ctx, s.Meta().ID, false); err != nil {
		t.Fatalf("new-conversation restart of an adopted Session: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })
	if id := s.Meta().ClaudeSessionID; id == "" {
		t.Fatal("new conversation did not assign a Claude Session ID")
	}
}
