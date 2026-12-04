package session

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/dxinli/claude-multi-session/internal/claude"
	"github.com/dxinli/claude-multi-session/internal/shell"
	"github.com/dxinli/claude-multi-session/internal/tmux"
)

// subscriberBuffer is the number of output chunks buffered per Attach.
const subscriberBuffer = 256

// paneChunk is the read size from the capture FIFO.
const paneChunk = 64 * 1024

// startSession creates the tmux session, the capture FIFO, the pipe and the
// Attach PTY, then starts the reader, drain and monitor goroutines.
func (m *Manager) startSession(ctx context.Context, s *Session) error {
	pipePath := filepath.Join(m.opts.StateDir, "pipes", s.meta.ID+".fifo")
	if err := os.MkdirAll(filepath.Dir(pipePath), 0o700); err != nil {
		return err
	}
	_ = os.Remove(pipePath)
	if err := syscall.Mkfifo(pipePath, 0o600); err != nil {
		return fmt.Errorf("创建 FIFO 失败: %w", err)
	}
	fd, err := syscall.Open(pipePath, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("打开 FIFO 失败: %w", err)
	}
	// Keep the write side open by ourselves, so readers never see EOF when the
	// tmux pipe restarts. Then switch to blocking reads.
	if err := syscall.SetNonblock(fd, false); err != nil {
		syscall.Close(fd)
		return fmt.Errorf("设置 FIFO 阻塞模式失败: %w", err)
	}
	s.pipe = pipePath
	s.pipeFile = os.NewFile(uintptr(fd), pipePath)

	if err := m.opts.Runner.NewSession(ctx, s.TmuxName(), s.meta.Cwd, m.paneCommand(s), s.meta.Cols, s.meta.Rows); err != nil {
		return err
	}
	if err := m.opts.Runner.SetSessionOptions(ctx, s.TmuxName()); err != nil {
		return err
	}
	if err := m.opts.Runner.PipePane(ctx, s.TmuxName(), "exec cat > "+shell.Quote(pipePath)); err != nil {
		return err
	}
	if err := m.startAttach(s); err != nil {
		return err
	}

	go s.readLoop()
	go s.drainLoop()
	go s.monitor()
	return nil
}

// startAttach starts the single tmux attach client on a PTY.
func (m *Manager) startAttach(s *Session) error {
	argv := m.opts.Runner.AttachCommand(s.TmuxName())
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = tmux.Environ()
	pt, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(s.meta.Cols), Rows: uint16(s.meta.Rows)})
	if err != nil {
		return fmt.Errorf("启动 Attach PTY 失败: %w", err)
	}
	s.mu.Lock()
	s.ptyFile = pt
	s.attachCmd = cmd
	s.mu.Unlock()
	go func() { _ = cmd.Wait() }()
	return nil
}

// reconnect detaches and starts a fresh Attach PTY; the tmux session and its
// size are kept.
func (m *Manager) reconnect(ctx context.Context, s *Session) error {
	s.mu.Lock()
	s.closed = false
	s.mu.Unlock()
	if err := m.startAttach(s); err != nil {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()
		return err
	}
	go s.drainLoop()
	return nil
}

// readLoop reads the capture FIFO and broadcasts Live Output.
func (s *Session) readLoop() {
	s.mu.Lock()
	f := s.pipeFile
	s.mu.Unlock()
	if f == nil {
		return
	}
	buf := make([]byte, paneChunk)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			s.broadcast(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

// drainLoop reads and discards Attach PTY output so tmux never blocks on an
// unread client.
func (s *Session) drainLoop() {
	s.mu.Lock()
	pt := s.ptyFile
	s.mu.Unlock()
	if pt == nil {
		return
	}
	buf := make([]byte, 32*1024)
	for {
		if _, err := pt.Read(buf); err != nil {
			return
		}
	}
}

// monitor polls the tmux session for death. Two consecutive missing polls are
// treated as exit, to tolerate a transient tmux failure.
func (s *Session) monitor() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	misses := 0
	for range ticker.C {
		s.mu.Lock()
		done := s.exited || s.monitorStopped
		closed := s.closed
		s.mu.Unlock()
		if done {
			return
		}
		if closed {
			// The Attach PTY died (e.g. the terminal was closed); reattach once so
			// later keyboard input still has a path into the pane.
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := s.mgr.reconnect(ctx, s)
			cancel()
			if err != nil {
				s.mgr.opts.Logger.Error("重建 Attach PTY 失败", "id", s.meta.ID, "err", err)
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		alive := s.mgr.opts.Runner.HasSession(ctx, s.TmuxName())
		if !alive {
			cancel()
			misses++
			if misses >= 2 {
				s.exit(-1)
				return
			}
			continue
		}
		dead, code, ok, err := s.mgr.opts.Runner.PaneDead(ctx, s.TmuxName())
		cancel()
		if err != nil || !ok {
			continue
		}
		misses = 0
		if dead {
			s.exit(code)
			return
		}
	}
}

// exit records the final screen, marks the Session exited, detaches and kills
// the tmux session.
func (s *Session) exit(code int) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	out, err := s.mgr.opts.Runner.CapturePane(ctx, s.TmuxName())
	cancel()
	if err == nil && out != "" {
		s.appendCapture([]byte(out))
	}

	s.markExited(code)
	s.detach()

	killCtx, killCancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = s.mgr.opts.Runner.KillSession(killCtx, s.TmuxName())
	killCancel()
	// The Attach PTY process may outlive the kill for a moment; a restart on the
	// same socket must not start a new tmux server while it is still exiting.
	s.waitAttach()

	s.mgr.persist()
	s.mgr.opts.Logger.Info("会话退出", "id", s.meta.ID, "exitCode", code)
}

// waitAttach waits until the Attach PTY's tmux client has exited, so the next
// tmux command runs after it. An exiting client can otherwise race a
// new-session and take the freshly started server down with it.
func (s *Session) waitAttach() {
	s.mu.Lock()
	cmd := s.attachCmd
	s.mu.Unlock()
	if cmd == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// appendCapture adds the final screen to Replay when the buffer is not already
// almost full.
func (s *Session) appendCapture(b []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ring.Total() >= int64(s.ring.Capacity())*3/4 {
		return
	}
	s.ring.Write(b)
}

// detach closes the Attach PTY and capture FIFO, keeping the tmux session.
func (s *Session) detach() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	pt := s.ptyFile
	s.ptyFile = nil
	pipe := s.pipeFile
	s.pipeFile = nil
	cmd := s.attachCmd
	s.mu.Unlock()

	if pt != nil {
		_ = pt.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if pipe != nil {
		_ = pipe.Close()
	}
}

// close stops the Attach PTY goroutines, kills the tmux session and removes the
// capture FIFO. The Manager also drops the Session and its metadata.
func (s *Session) close(ctx context.Context) {
	s.markClosed()
	s.detach()

	killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	_ = s.mgr.opts.Runner.KillSession(killCtx, s.TmuxName())
	cancel()

	if s.pipe != "" {
		_ = os.Remove(s.pipe)
	}
}

// markClosed closes Done so a connected Attach sees the Session exit, and stops
// the monitor without recording an exit code. The Manager removes the Session
// from the list immediately after.
func (s *Session) markClosed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.monitorStopped = true
	if s.exitCh == nil {
		s.exitCh = make(chan struct{})
		close(s.exitCh)
		return
	}
	// markExited may already have closed Done when the pane died just before
	// Close; closing it twice would panic.
	select {
	case <-s.exitCh:
	default:
		close(s.exitCh)
	}
}

// cleanupFailed removes resources after a failed start. The tmux session may or
// may not exist.
func (s *Session) cleanupFailed() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = s.mgr.opts.Runner.KillSession(ctx, s.TmuxName())
	cancel()
	s.detach()
	if s.pipe != "" {
		_ = os.Remove(s.pipe)
	}
}

// paneCommand builds the tmux command line for the pane. The login shell
// restores the user's PATH, so the service does not need the interactive shell
// environment.
func (m *Manager) paneCommand(s *Session) string {
	if m.opts.PaneCommand != nil {
		return m.opts.PaneCommand(s)
	}
	s.mu.Lock()
	resume := s.resume
	s.mu.Unlock()
	return claude.PaneCommand(s.claudePath, s.meta.ClaudeSessionID, s.meta.Cwd, resume)
}
