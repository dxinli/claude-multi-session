package terminal

import (
	"context"
	"os"
	"time"

	"github.com/creack/pty"

	"github.com/dxinli/claude-multi-session/internal/session"
)

func resizePTY(pt *os.File, cols, rows int) error {
	return pty.Setsize(pt, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// broadcast appends Live Output and fans it out without blocking. A slow Attach
// drops chunks.
func (t *Terminal) broadcast(p []byte) {
	chunk := session.Clone(p)
	t.mgr.mu.Lock()
	t.ring.Write(chunk)
	t.last = time.Now()
	for sub := range t.subs {
		select {
		case sub.Out <- chunk:
		default:
		}
	}
	t.mgr.mu.Unlock()
}

func (t *Terminal) readLoop() {
	t.mgr.mu.Lock()
	f := t.pipeFile
	t.mgr.mu.Unlock()
	if f == nil {
		return
	}
	buf := make([]byte, 32*1024)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			t.broadcast(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (t *Terminal) drainLoop() {
	t.mgr.mu.Lock()
	pt := t.ptyFile
	t.mgr.mu.Unlock()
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

// monitor polls tmux for the shell's death. Two consecutive missing polls are
// treated as exit, to tolerate a transient tmux failure.
func (t *Terminal) monitor() {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	misses := 0
	for range ticker.C {
		t.mgr.mu.Lock()
		done := t.exited || t.monitorStop
		closed := t.closed
		t.mgr.mu.Unlock()
		if done {
			return
		}
		if closed {
			err := t.mgr.reconnect(t)
			if err != nil {
				t.mgr.opts.Logger.Error("重建终端 Attach PTY 失败", "id", t.meta.ID, "err", err)
			}
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		alive := t.mgr.opts.Runner.HasSession(ctx, t.TmuxName())
		if !alive {
			cancel()
			misses++
			if misses >= 2 {
				t.exit(-1)
				return
			}
			continue
		}
		dead, code, ok, err := t.mgr.opts.Runner.PaneDead(ctx, t.TmuxName())
		cancel()
		if err != nil || !ok {
			continue
		}
		misses = 0
		if dead {
			t.exit(code)
			return
		}
	}
}

// exit records the final screen, marks the Terminal exited, detaches and kills
// the tmux session.
func (t *Terminal) exit(code int) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	out, err := t.mgr.opts.Runner.CapturePane(ctx, t.TmuxName())
	cancel()
	if err == nil && out != "" {
		t.appendCapture([]byte(out))
	}

	t.mgr.markExited(t, code)
	t.detach()

	killCtx, killCancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = t.mgr.opts.Runner.KillSession(killCtx, t.TmuxName())
	killCancel()
	t.waitAttach()

	t.mgr.persist()
	t.mgr.opts.Logger.Info("终端退出", "id", t.meta.ID, "exitCode", code)
}

func (t *Terminal) appendCapture(b []byte) {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	if t.ring.Total() >= int64(t.ring.Capacity())*3/4 {
		return
	}
	t.ring.Write(b)
}

// detach closes the Attach PTY, the capture pipe and the tmux client. It does
// not kill the tmux session.
func (t *Terminal) detach() {
	t.mgr.mu.Lock()
	if t.closed {
		t.mgr.mu.Unlock()
		return
	}
	t.closed = true
	pt := t.ptyFile
	t.ptyFile = nil
	pipe := t.pipeFile
	t.pipeFile = nil
	cmd := t.attachCmd
	t.mgr.mu.Unlock()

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

// close stops the monitor, kills tmux and removes the FIFO.
func (t *Terminal) close(ctx context.Context) {
	t.markClosed()
	t.detach()

	killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	_ = t.mgr.opts.Runner.KillSession(killCtx, t.TmuxName())
	cancel()

	if t.pipe != "" {
		_ = os.Remove(t.pipe)
	}
}

func (t *Terminal) markClosed() {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	t.monitorStop = true
	t.closeDoneLocked()
}

func (t *Terminal) waitAttach() {
	t.mgr.mu.Lock()
	done := t.attachDone
	t.mgr.mu.Unlock()
	if done == nil {
		return
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}
