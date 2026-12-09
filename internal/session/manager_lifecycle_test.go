package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/tmux"
)

// stubLogger records log calls so a test can notice error paths.
type stubLogger struct {
	mu     sync.Mutex
	infos  int
	errors []string
}

func (l *stubLogger) Info(string, ...any) {
	l.mu.Lock()
	l.infos++
	l.mu.Unlock()
}

func (l *stubLogger) Error(msg string, _ ...any) {
	l.mu.Lock()
	l.errors = append(l.errors, msg)
	l.mu.Unlock()
}

func (l *stubLogger) noErrors(t *testing.T) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.errors) > 0 {
		t.Fatalf("logger reported errors: %v", l.errors)
	}
}

// newTestManager builds a Manager on a temporary StateDir and a private tmux
// socket. The pane command is a flag; nothing runs claude (DESIGN §15).
func newTestManager(t *testing.T) (*Manager, *stubLogger) {
	t.Helper()
	return newTestManagerAt(t, t.TempDir())
}

// newTestManagerAt opens a Manager over an existing StateDir, to check what a
// restarted service reads back.
func newTestManagerAt(t *testing.T, dir string) (*Manager, *stubLogger) {
	t.Helper()
	return newTestManagerPaneAt(t, dir, func(*Session) string { return "exec sleep 30" })
}

// newTestManagerPaneAt is newTestManagerAt with a custom pane command, so a
// test can make the pane exit on its own or capture what reached the pane.
func newTestManagerPaneAt(t *testing.T, dir string, pane func(*Session) string) (*Manager, *stubLogger) {
	t.Helper()
	return newTestManagerWithProjects(t, dir, pane, "")
}

// newTestManagerWithProjects is newTestManagerPaneAt with the Observed Session
// projects directory fixed at construction, the way the service configures it.
// Callers create the directory themselves when the manager needs it to exist.
func newTestManagerWithProjects(t *testing.T, dir string, pane func(*Session) string, projectsDir string) (*Manager, *stubLogger) {
	t.Helper()
	socket := fmt.Sprintf("cms_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	runner := &tmux.Runner{SocketName: socket}
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})
	logger := &stubLogger{}
	m, err := NewManager(Options{
		Runner:      runner,
		StateDir:    filepath.Join(dir, "state"),
		Logger:      logger,
		PaneCommand: pane,
		ProjectsDir: projectsDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, logger
}

// addSession inserts a Session without starting tmux, for tests of listing,
// renaming and persistence.
func addSession(t *testing.T, m *Manager, name, cwd string, exited bool, createdAt time.Time) *Session {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	meta := Meta{
		ID:              newID(),
		Name:            UniqueName(name, m.liveNamesLocked()),
		Cwd:             cwd,
		Tool:            "claude",
		ClaudeSessionID: newID(),
		CreatedAt:       createdAt,
		Cols:            m.opts.Cols,
		Rows:            m.opts.Rows,
	}
	s := newSession(m, meta)
	s.exited = exited
	s.last = createdAt
	m.sessions[meta.ID] = s
	m.persistLocked()
	return s
}

func TestListReportsNameCwdStateAndLastOutput(t *testing.T) {
	m, _ := newTestManager(t)
	base := time.Now()
	run := addSession(t, m, "first", "/srv/first", false, base)
	addSession(t, m, "second", "/srv/second", true, base.Add(time.Second))

	got := m.List()
	if len(got) != 2 {
		t.Fatalf("List = %d entries, want 2", len(got))
	}
	if got[0].ID != run.meta.ID || got[0].Name != "first" || got[0].Cwd != "/srv/first" {
		t.Fatalf("first entry = %+v", got[0])
	}
	if got[0].State != StateRunning || got[0].LastOutputAt.IsZero() {
		t.Fatalf("first entry state/time = %q/%v", got[0].State, got[0].LastOutputAt)
	}
	if got[1].State != StateExited {
		t.Fatalf("second entry state = %q, want exited", got[1].State)
	}
}

func TestCreateDefaultNameAndCollisionSuffix(t *testing.T) {
	m, logger := newTestManager(t)
	cwd := t.TempDir()

	// An exited Session's name is reusable, so the base name is still free.
	addSession(t, m, filepath.Base(cwd), cwd, true, time.Now())

	m.mu.Lock()
	first := UniqueName(filepath.Base(cwd), m.liveNamesLocked())
	m.mu.Unlock()
	if first != filepath.Base(cwd) {
		t.Fatalf("first name = %q, want the directory base name", first)
	}

	live := addSession(t, m, filepath.Base(cwd), cwd, false, time.Now())
	m.mu.Lock()
	second := UniqueName(filepath.Base(cwd), m.liveNamesLocked())
	m.mu.Unlock()
	if second != filepath.Base(cwd)+"-2" {
		t.Fatalf("second name = %q, want %q", second, filepath.Base(cwd)+"-2")
	}
	if live.Meta().Name != filepath.Base(cwd) {
		t.Fatalf("live name = %q", live.Meta().Name)
	}
	logger.noErrors(t)
}

func TestCreateRejectsMissingCwdWithReason(t *testing.T) {
	m, _ := newTestManager(t)
	_, err := m.Create(context.Background(), "x", "/no/such/directory")
	if err == nil {
		t.Fatal("Create accepted a missing cwd")
	}
	if !strings.Contains(err.Error(), "/no/such/directory") {
		t.Fatalf("error %q does not name the path", err)
	}
	_, err = m.Create(context.Background(), "x", "  ")
	if err == nil {
		t.Fatal("Create accepted an empty cwd")
	}
}

func TestRenameRules(t *testing.T) {
	m, _ := newTestManager(t)
	a := addSession(t, m, "alpha", "/a", false, time.Now())
	b := addSession(t, m, "beta", "/b", false, time.Now())
	gone := addSession(t, m, "gone", "/g", true, time.Now())

	if err := m.Rename(a.meta.ID, "  gamma  "); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got := a.Meta().Name; got != "gamma" {
		t.Fatalf("name = %q, want gamma", got)
	}
	if err := m.Rename(a.meta.ID, "beta"); err == nil {
		t.Fatal("rename to a live name succeeded")
	}
	if err := m.Rename(a.meta.ID, "   "); err == nil {
		t.Fatal("rename to a blank name succeeded")
	}
	if err := m.Rename(a.meta.ID, "gamma"); err != nil {
		t.Fatalf("rename to the current name: %v", err)
	}
	// A live name is taken even when the other Session is exited.
	if err := m.Rename(gone.meta.ID, "beta"); err == nil {
		t.Fatal("rename of an exited Session to a live name succeeded")
	}
	if err := m.Rename("missing", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("rename missing = %v, want ErrNotFound", err)
	}
	if got := b.Meta().Name; got != "beta" {
		t.Fatalf("beta was changed to %q", got)
	}
}

func TestRenamePersists(t *testing.T) {
	m, _ := newTestManager(t)
	s := addSession(t, m, "alpha", "/a", false, time.Now())
	if err := m.Rename(s.meta.ID, "renamed"); err != nil {
		t.Fatal(err)
	}

	reloaded, _ := newTestManagerAt(t, filepath.Dir(filepath.Dir(m.metaPath)))
	got, ok := reloaded.Get(s.meta.ID)
	if !ok {
		t.Fatal("reloaded Manager lost the Session")
	}
	if name := got.Meta().Name; name != "renamed" {
		t.Fatalf("reloaded name = %q, want renamed", name)
	}
}

func TestCloseRemovesAndFreesName(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux 不可用，跳过关闭会话测试")
	}
	ctx := context.Background()
	m, logger := newTestManager(t)
	first, err := m.Create(ctx, "work", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if name := first.Meta().Name; name != "work" {
		t.Fatalf("name = %q, want work", name)
	}

	if err := m.Close(ctx, first.meta.ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, ok := m.Get(first.meta.ID); ok {
		t.Fatal("closed Session is still listed")
	}
	if entries := m.List(); len(entries) != 0 {
		t.Fatalf("List after close = %+v", entries)
	}
	if err := m.Close(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("close missing = %v, want ErrNotFound", err)
	}

	second, err := m.Create(ctx, "work", t.TempDir())
	if err != nil {
		t.Fatalf("create after close: %v", err)
	}
	if name := second.Meta().Name; name != "work" {
		t.Fatalf("reused name = %q, want work", name)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), second.meta.ID) })
	logger.noErrors(t)
}

func TestClosePersistsRemoval(t *testing.T) {
	ctx := context.Background()
	m, _ := newTestManager(t)
	keep := addSession(t, m, "keep", "/k", true, time.Now())
	drop := addSession(t, m, "drop", "/d", false, time.Now())
	// Exit first: markExited closes Done, and Close must not close it again.
	drop.markExited(1)
	// An exited Session has no tmux session; Close still removes its metadata.
	if err := m.Close(ctx, drop.meta.ID); err != nil {
		t.Fatalf("close: %v", err)
	}

	data, err := os.ReadFile(m.metaPath)
	if err != nil {
		t.Fatal(err)
	}
	var metas []Meta
	if err := json.Unmarshal(data, &metas); err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 || metas[0].ID != keep.meta.ID {
		t.Fatalf("sessions.json = %+v, want only %s", metas, keep.meta.ID)
	}
}
