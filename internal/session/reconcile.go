package session

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dxinli/claude-multi-session/internal/tmux"
)

// tmuxPrefix starts the name of every tmux session a Session owns. A cms_*
// tmux session with no metadata has been orphaned: the service lost its
// metadata, or the state directory was removed while tmux kept running.
const tmuxPrefix = "cms_"

// exitedRetention is how long an exited Session stays listed before Reconcile
// removes it.
const exitedRetention = 7 * 24 * time.Hour

// Reconcile aligns the loaded Session metadata with the tmux server after a
// service start:
//
//   - a Session whose tmux session is alive is reconnected: its capture FIFO and
//     pipe-pane are restored, and Replay is filled from capture-pane;
//   - a Session whose pane died while the service was down is marked exited with
//     the pane's exit code, and its tmux session is killed;
//   - a Session whose tmux session is gone stays exited and keeps its exit
//     record;
//   - a cms_* tmux session with no metadata is adopted, named after its pane's
//     current directory;
//   - exited Sessions older than exitedRetention are removed.
//
// A tmux server that cannot be listed is reported as an error and nothing is
// changed: marking every Session exited on a transient failure would lose the
// ones that are still running.
func (m *Manager) Reconcile(ctx context.Context) error {
	infos, err := m.opts.Runner.ListSessionsDetail(ctx)
	if err != nil {
		return fmt.Errorf("列出 tmux 会话失败: %w", err)
	}
	live := make(map[string]tmux.SessionInfo, len(infos))
	for _, info := range infos {
		live[info.Name] = info
	}

	m.mu.Lock()
	current := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		current = append(current, s)
	}
	m.mu.Unlock()

	registered := make(map[string]bool, len(current))
	for _, s := range current {
		name := s.TmuxName()
		registered[name] = true
		info, alive := live[name]
		if err := m.restoreSession(ctx, s, info, alive); err != nil {
			m.opts.Logger.Error("重连会话失败", "id", s.meta.ID, "err", err)
			// Leave no half-attached Session behind: the pane is killed and the
			// Session becomes exited, so the user can restart it.
			s.exit(-1)
		}
	}

	for _, info := range infos {
		if !registered[info.Name] && strings.HasPrefix(info.Name, tmuxPrefix) {
			m.adopt(ctx, info)
		}
	}

	m.prune(time.Now())
	// Persist whether or not a prune ran: the exit records found above must
	// survive the next restart.
	m.persist()
	return nil
}

// restoreSession brings one loaded Session in line with its tmux session. On a
// live pane it reconnects and refills Replay; on a dead or missing pane it stays
// exited.
func (m *Manager) restoreSession(ctx context.Context, s *Session, info tmux.SessionInfo, alive bool) error {
	if !alive {
		// A Session with a recorded exit (killed by the previous run) keeps it. One
		// loaded as exited only because the service could not check tmux gets an
		// exit recorded now.
		if !s.hasExited() || s.Meta().ExitedAt.IsZero() {
			s.markDeadPane(-1)
			m.opts.Logger.Info("会话在服务停止期间消失", "id", s.meta.ID)
		}
		return nil
	}
	if info.Dead {
		m.retireDeadPane(ctx, s, info.ExitCode)
		m.opts.Logger.Info("会话在服务停止期间退出", "id", s.meta.ID, "exitCode", info.ExitCode)
		return nil
	}
	s.prepareReconnect(m.opts.RingSize)
	// The pane may have been started with --settings before the service
	// restarted; rewrite the file so it remains readable and carries the same
	// persisted token. Adopted Sessions were not started by this service, so
	// they have no --settings to refresh.
	if s.meta.TmuxName == "" {
		m.ensureHookSettings(s)
	}
	if err := m.attachExisting(ctx, s); err != nil {
		return err
	}
	m.fillReplay(ctx, s)
	m.opts.Logger.Info("重连会话", "id", s.meta.ID)
	return nil
}

// retireDeadPane records a pane that died while the service was down: the exit
// code, the last screen in Replay, and the tombstone tmux session it leaves
// behind (remain-on-exit keeps the dead pane) is killed.
func (m *Manager) retireDeadPane(ctx context.Context, s *Session, code int) {
	if out, err := m.opts.Runner.CapturePane(ctx, s.TmuxName()); err == nil && out != "" {
		s.appendCapture([]byte(out))
	}
	s.markDeadPane(code)
	killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	_ = m.opts.Runner.KillSession(killCtx, s.TmuxName())
	cancel()
}

// fillReplay appends the current pane screen to Replay. The ring buffer lives in
// memory, so after a restart it is empty until this runs; an Attach then gets
// the screen before new output arrives.
func (m *Manager) fillReplay(ctx context.Context, s *Session) {
	out, err := m.opts.Runner.CapturePane(ctx, s.TmuxName())
	if err != nil {
		m.opts.Logger.Error("截图填充回放失败", "id", s.meta.ID, "err", err)
		return
	}
	if out != "" {
		s.appendCapture([]byte(out))
	}
}

// adopt registers a tmux session that has no metadata. It gets a fresh Session
// ID and keeps the existing tmux session name, so its pane stays reachable. The
// Claude Session ID starts empty: the process in the pane was started without
// metadata, so its conversation ID is unknown, and a resume restart has nothing
// to continue; restarting as a new conversation works.
func (m *Manager) adopt(ctx context.Context, info tmux.SessionInfo) {
	cwd := strings.TrimSpace(info.CurrentPath)
	if cwd == "" {
		cwd = "/"
	}
	base := filepath.Base(cwd)
	if base == "/" || base == "." || base == "" {
		base = "adopted"
	}
	cols, rows := info.Cols, info.Rows
	if cols <= 0 {
		cols = m.opts.Cols
	}
	if rows <= 0 {
		rows = m.opts.Rows
	}

	m.mu.Lock()
	taken := m.liveNamesLocked()
	for id := range m.closing {
		if s, ok := m.sessions[id]; ok {
			taken = append(taken, s.Meta().Name)
		}
	}
	// The pane command may still carry --session-id/--resume. Recovering it
	// makes the adopted Session's Transcript readable and allows a resume
	// restart; without it the Session has only "new conversation".
	claudeSessionID := ""
	if info.PanePID > 0 {
		claudeSessionID = m.sessionIDFromProcess(info.PanePID)
	}
	meta := Meta{
		ID:              newID(),
		Name:            UniqueName(base, taken),
		Cwd:             cwd,
		Tool:            "claude",
		ClaudeSessionID: claudeSessionID,
		CreatedAt:       time.Now(),
		Cols:            cols,
		Rows:            rows,
		TmuxName:        info.Name,
	}
	s := newSession(m, meta)
	m.sessions[meta.ID] = s
	m.mu.Unlock()

	if info.Dead {
		m.retireDeadPane(ctx, s, info.ExitCode)
		m.opts.Logger.Info("收养已退出的会话", "id", meta.ID, "tmux", info.Name, "cwd", cwd)
		return
	}
	s.prepareReconnect(m.opts.RingSize)
	if err := m.attachExisting(ctx, s); err != nil {
		m.opts.Logger.Error("收养会话失败", "id", meta.ID, "tmux", info.Name, "err", err)
		// Keep the pane running rather than killing someone else's process: mark
		// the Session exited with no exit code, and leave the tmux session as it is.
		s.abandonAdopted()
		return
	}
	m.fillReplay(ctx, s)
	m.opts.Logger.Info("收养会话", "id", meta.ID, "tmux", info.Name, "cwd", cwd)
}

// prune removes exited Sessions whose recorded exit is at least
// exitedRetention old. A Session with no exit time is never pruned: its
// creation age says nothing about when it exited.
func (m *Manager) prune(now time.Time) int {
	m.mu.Lock()
	drop := make([]*Session, 0)
	for id, s := range m.sessions {
		if m.closing[id] || !s.prunable(now, exitedRetention) {
			continue
		}
		drop = append(drop, s)
	}
	for _, s := range drop {
		delete(m.sessions, s.meta.ID)
	}
	m.pruneClosedLocked(now)
	if len(drop) > 0 {
		m.persistLocked()
	}
	m.mu.Unlock()

	for _, s := range drop {
		id := s.meta.ID
		_ = os.Remove(filepath.Join(m.opts.StateDir, "pipes", id+".fifo"))
		m.removeHookSettings(id)
		m.opts.Logger.Info("清理过期会话", "id", id)
	}
	return len(drop)
}

// prunable reports whether the Session is exited and its recorded exit is at
// least retention old.
func (s *Session) prunable(now time.Time, retention time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exited && !s.meta.ExitedAt.IsZero() && now.Sub(s.meta.ExitedAt) >= retention
}
