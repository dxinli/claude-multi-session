package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/tmux"
)

// newTestRunner returns a private tmux socket that several Managers can share,
// so a test can simulate a service restart over the same tmux server.
func newTestRunner(t *testing.T) *tmux.Runner {
	t.Helper()
	socket := fmt.Sprintf("cms_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})
	return &tmux.Runner{SocketName: socket}
}

// newTestManagerOn opens a Manager over dir's state directory on an existing
// runner, the way a restarted service opens the same state and tmux socket.
func newTestManagerOn(t *testing.T, dir string, runner *tmux.Runner) (*Manager, *stubLogger) {
	t.Helper()
	logger := &stubLogger{}
	m, err := NewManager(Options{
		Runner:      runner,
		StateDir:    filepath.Join(dir, "state"),
		Logger:      logger,
		PaneCommand: func(*Session) string { return "exec sleep 30" },
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, logger
}

// runTmux runs a tmux command on the Manager's socket, failing the test on error.
func runTmux(t *testing.T, m *Manager, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	argv := append([]string{"-L", m.opts.Runner.SocketName}, args...)
	out, err := exec.CommandContext(ctx, "tmux", argv...).Output()
	if err != nil {
		t.Fatalf("tmux %v: %v", args, err)
	}
	return string(out)
}

// writeInput types into a Session's pane through the Attach PTY, so the screen
// the pane draws is visible to capture-pane after a restart.
func writeInput(t *testing.T, s *Session, text string) {
	t.Helper()
	if err := s.WriteInput([]byte(text)); err != nil {
		t.Fatal(err)
	}
}

// waitUntil polls cond until it is true or the timeout passes.
func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("等待条件超时")
}

func dirName(path string) string {
	for i := len(path) - 1; i >= 0; i-- {
		if path[i] == '/' {
			return path[i+1:]
		}
	}
	return path
}

func parentOfStateDir(m *Manager) string {
	p := m.opts.StateDir
	for len(p) > 1 && p[len(p)-1] == '/' {
		p = p[:len(p)-1]
	}
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return p
}
