package terminal

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/tmux"
)

func skipWithoutTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux 不可用，跳过 Terminal 测试")
	}
}

func newTestManager(t *testing.T, shellCommand func(string) string) (*Manager, *tmux.Runner, string) {
	t.Helper()
	skipWithoutTmux(t)
	dir := t.TempDir()
	conf := filepath.Join(dir, "tmux.conf")
	if err := os.WriteFile(conf, []byte(tmux.DefaultConfigFile), 0o600); err != nil {
		t.Fatal(err)
	}
	socket := fmt.Sprintf("cms_term_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	runner := &tmux.Runner{SocketName: socket, ConfigPath: conf}
	stateDir := filepath.Join(dir, "state")
	m, err := NewManager(Options{
		Runner:       runner,
		StateDir:     stateDir,
		Logger:       discardLogger{},
		ShellCommand: shellCommand,
		RingSize:     64 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		m.Shutdown()
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})
	return m, runner, stateDir
}

func TestCreateListClose(t *testing.T) {
	ctx := context.Background()
	m, runner, _ := newTestManager(t, func(string) string { return "exec sleep 30" })
	cwd := t.TempDir()

	first, err := m.Create(ctx, "shell", cwd)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !runner.HasSession(ctx, first.TmuxName()) {
		t.Fatal("tmux session was not created")
	}
	list := m.List()
	if len(list) != 1 || list[0].State != "running" || list[0].Name != "shell" {
		t.Fatalf("list = %+v", list)
	}
	if !strings.HasPrefix(first.TmuxName(), "cmst_") {
		t.Fatalf("tmux name = %q, want cmst_ prefix", first.TmuxName())
	}

	second, err := m.Create(ctx, "shell", cwd)
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if second.Meta().Name != "shell-2" {
		t.Fatalf("second name = %q, want shell-2", second.Meta().Name)
	}

	if err := m.Close(ctx, first.Meta().ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	if runner.HasSession(ctx, first.TmuxName()) {
		t.Fatal("tmux session survived Close")
	}
	if got := m.List(); len(got) != 1 || got[0].ID != second.Meta().ID {
		t.Fatalf("list after close = %+v", got)
	}
	if err := m.Close(ctx, first.Meta().ID); err != ErrNotFound {
		t.Fatalf("second close error = %v, want ErrNotFound", err)
	}
}

func TestReconcileRestoresTerminal(t *testing.T) {
	ctx := context.Background()
	m1, runner, stateDir := newTestManager(t, func(string) string { return "exec sleep 30" })
	created, err := m1.Create(ctx, "restored", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	m1.Shutdown()

	m2, err := NewManager(Options{
		Runner:       runner,
		StateDir:     stateDir,
		Logger:       discardLogger{},
		ShellCommand: func(string) string { return "exec sleep 30" },
		RingSize:     64 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m2.Shutdown() })
	if err := m2.Reconcile(ctx); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	restored, ok := m2.Get(created.Meta().ID)
	if !ok {
		t.Fatal("reconcile dropped the Terminal")
	}
	if info := restored.Info(); info.State != "running" {
		t.Fatalf("state = %q, want running", info.State)
	}
	m2.mu.Lock()
	attached := restored.ptyFile != nil
	m2.mu.Unlock()
	if !attached {
		t.Fatal("reconcile did not start an Attach PTY")
	}
	if err := m2.Close(ctx, created.Meta().ID); err != nil {
		t.Fatalf("close restored: %v", err)
	}
}

func TestInputOutput(t *testing.T) {
	ctx := context.Background()
	m, _, _ := newTestManager(t, func(string) string { return "exec cat" })
	term, err := m.Create(ctx, "cat", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), term.Meta().ID) })

	sub, _ := term.Subscribe()
	defer term.Unsubscribe(sub)

	deadline := time.After(5 * time.Second)
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = term.WriteInput([]byte("hello\r"))
	}()
	var seen strings.Builder
	for {
		select {
		case chunk := <-sub.Out:
			seen.Write(chunk)
			if strings.Contains(seen.String(), "hello") {
				return
			}
		case <-deadline:
			t.Fatalf("did not see input echoed through the pane; got %q", seen.String())
		}
	}
}
