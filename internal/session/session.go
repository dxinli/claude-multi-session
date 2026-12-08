// Package session owns Session policy: lifecycle, tmux interaction, the Attach
// PTY, Live Output capture, Replay and metadata.
package session

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/creack/pty"
)

// Logger is the small logging surface used by the manager.
type Logger interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
}

// State is the Session State exposed to clients.
type State string

const (
	StateRunning  State = "running"
	StateAttached State = "attached"
	StateExited   State = "exited"
)

// Meta is the Session metadata. It is persisted in sessions.json.
type Meta struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Cwd             string    `json:"cwd"`
	Tool            string    `json:"tool"`
	ClaudeSessionID string    `json:"claudeSessionId"`
	Command         string    `json:"command,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	Cols            int       `json:"cols"`
	Rows            int       `json:"rows"`
	ExitCode        *int      `json:"exitCode,omitempty"`
	ExitedAt        time.Time `json:"exitedAt,omitempty"`
	// TmuxName is the tmux session name, set only for an adopted Session whose
	// tmux session is not cms_<ID>. Normal Sessions derive it from ID.
	TmuxName string `json:"tmuxName,omitempty"`
	// HookToken authenticates this Session's hook endpoint. It is persisted so
	// that a service restart can rewrite the settings file with the same token;
	// the running claude process may have loaded the old file already.
	HookToken string `json:"hookToken,omitempty"`
}

// Info is the Session view returned by the HTTP API.
type Info struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Cwd          string    `json:"cwd"`
	State        State     `json:"state"`
	CreatedAt    time.Time `json:"createdAt"`
	LastOutputAt time.Time `json:"lastOutputAt"`
	ExitCode     *int      `json:"exitCode,omitempty"`
	Cols         int       `json:"cols"`
	Rows         int       `json:"rows"`
	// Adopted marks an Adopted Session, which has no conversation to resume.
	Adopted bool `json:"adopted,omitempty"`
	// Trusted reports whether Claude Code has accepted the workspace trust
	// dialog for Cwd. Hooks do not run before that, so the page explains it.
	Trusted bool `json:"trusted"`
}

// Subscriber is one Attach.
type Subscriber struct {
	Out chan []byte
}

// Session is one Session: metadata, Attach PTY, capture FIFO, Replay buffer and
// subscribers.
type Session struct {
	mu sync.Mutex

	meta   Meta
	exited bool
	closed bool
	// monitorStopped makes the monitor quit without marking the Session exited;
	// it is set by Close, which removes the Session entirely.
	monitorStopped bool
	last           time.Time

	ring   *Ring
	subs   map[*Subscriber]struct{}
	exitCh chan struct{}

	ptyFile   *os.File
	attachCmd *exec.Cmd
	// attachDone closes when the Attach PTY's tmux client exits.
	attachDone chan struct{}
	pipeFile   *os.File
	pipe       string

	claudePath string
	// settingsPath is the per-session hook settings file passed with
	// --settings. It is empty until the file has been written (or when hooks
	// are not configured), and then the pane command omits the flag.
	settingsPath string
	// resume starts claude with --resume instead of --session-id, continuing the
	// existing conversation instead of starting an empty one.
	resume bool
	// restarting guards Restart so two requests cannot start two tmux sessions.
	restarting bool
	mgr        *Manager
}

func newSession(m *Manager, meta Meta) *Session {
	return &Session{
		meta: meta,
		ring: NewRing(defaultRingSize),
		subs: make(map[*Subscriber]struct{}),
		mgr:  m,
	}
}

func tmuxName(id string) string { return "cms_" + id }

// TmuxName returns the tmux session name.
func (s *Session) TmuxName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.meta.TmuxName != "" {
		return s.meta.TmuxName
	}
	return tmuxName(s.meta.ID)
}

// Meta returns a copy of the metadata.
func (s *Session) Meta() Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.meta
}

// setName changes the Session Name.
func (s *Session) setName(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.meta.Name = name
}

// hasExited reports whether the Session has exited.
func (s *Session) hasExited() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exited
}

// beginRestart claims the Session for a restart and reports false when another
// restart already holds it.
func (s *Session) beginRestart() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.restarting {
		return false
	}
	s.restarting = true
	return true
}

func (s *Session) endRestart() {
	s.mu.Lock()
	s.restarting = false
	s.mu.Unlock()
}

// prepareRestart turns an exited Session back into a startable one: the exit is
// cleared, Replay starts empty for the new claude process, Done is replaced with
// a fresh channel, and the Claude Session ID is kept only when resuming.
func (s *Session) prepareRestart(claudePath string, resume bool, ringSize int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exited = false
	s.closed = false
	s.monitorStopped = false
	s.meta.ExitCode = nil
	s.meta.ExitedAt = time.Time{}
	s.exitCh = make(chan struct{})
	s.ring = NewRing(ringSize)
	if !resume {
		s.meta.ClaudeSessionID = newID()
	}
	s.resume = resume
	s.claudePath = claudePath
	// The path is rewritten before the new pane starts; do not carry a stale
	// one from the previous process.
	s.settingsPath = ""
}

// markDeadPane records an exit found at service start: the pane died while the
// service was down. Done is closed, so an Attach made after the restart sees the
// exit frame instead of waiting forever.
func (s *Session) markDeadPane(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exited = true
	s.meta.ExitedAt = time.Now()
	s.meta.ExitCode = &code
	s.closeDoneLocked()
}

// closeDoneLocked closes Done exactly once. The caller holds s.mu.
func (s *Session) closeDoneLocked() {
	if s.exitCh == nil {
		s.exitCh = make(chan struct{})
		close(s.exitCh)
		return
	}
	select {
	case <-s.exitCh:
	default:
		close(s.exitCh)
	}
}

// prepareReconnect turns a loaded Session into one ready to reconnect: the exit
// flag and any exit record left by metadata are cleared and Replay starts empty,
// since this process captured no Live Output yet (Reconcile fills it from
// capture-pane). It is also used for an adopted Session.
func (s *Session) prepareReconnect(ringSize int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exited = false
	s.closed = false
	s.monitorStopped = false
	s.meta.ExitCode = nil
	s.meta.ExitedAt = time.Time{}
	s.exitCh = make(chan struct{})
	s.ring = NewRing(ringSize)
}

// abandonAdopted marks an adopted Session exited without closing Done, after its
// reconnect failed: the tmux session is not ours to kill, so it stays listed as
// exited with no exit code until it is closed or pruned.
func (s *Session) abandonAdopted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.exited = true
}

// Info returns the current Session view.
func (s *Session) Info() Info {
	s.mu.Lock()
	state := StateRunning
	switch {
	case s.exited:
		state = StateExited
	case len(s.subs) > 0:
		state = StateAttached
	}
	info := Info{
		ID:           s.meta.ID,
		Name:         s.meta.Name,
		Cwd:          s.meta.Cwd,
		State:        state,
		CreatedAt:    s.meta.CreatedAt,
		LastOutputAt: s.last,
		Cols:         s.meta.Cols,
		Rows:         s.meta.Rows,
		Adopted:      s.meta.TmuxName != "",
	}
	if s.meta.ExitCode != nil {
		code := *s.meta.ExitCode
		info.ExitCode = &code
	}
	cwd := s.meta.Cwd
	s.mu.Unlock()
	// Trust lives in Claude's config, not in this Session: read it without the
	// lock so a slow disk cannot block the list.
	if s.mgr != nil {
		info.Trusted = s.mgr.trust(cwd)
	}
	return info
}

// Subscribe registers an Attach. The snapshot is taken atomically with the
// registration, so Replay and the live stream have no gap.
func (s *Session) Subscribe() (*Subscriber, []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sub := &Subscriber{Out: make(chan []byte, subscriberBuffer)}
	s.subs[sub] = struct{}{}
	return sub, s.ring.Snapshot()
}

// Unsubscribe removes an Attach.
func (s *Session) Unsubscribe(sub *Subscriber) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subs, sub)
}

// WriteInput sends bytes to the Attach PTY.
func (s *Session) WriteInput(b []byte) error {
	s.mu.Lock()
	pt := s.ptyFile
	closed := s.closed
	s.mu.Unlock()
	if closed || pt == nil {
		return errors.New("会话未连接")
	}
	_, err := pt.Write(b)
	return err
}

// Resize changes the Terminal Size by resizing the Attach PTY. The tmux window
// follows its attached client, so the pane changes without a tmux command.
func (s *Session) Resize(cols, rows int) error {
	cols, rows = clampSize(cols, rows)
	s.mu.Lock()
	pt := s.ptyFile
	closed := s.closed
	s.meta.Cols = cols
	s.meta.Rows = rows
	s.mu.Unlock()
	if !closed && pt != nil {
		if err := pty.Setsize(pt, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
			return err
		}
	}
	s.mgr.persist()
	return nil
}

// Done returns a channel closed when the Session exits.
func (s *Session) Done() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exitCh == nil {
		s.exitCh = make(chan struct{})
	}
	return s.exitCh
}

// broadcast appends Live Output and fans it out. The lock is held only for the
// ring write and non-blocking sends: a slow Attach drops chunks, never blocks.
func (s *Session) broadcast(p []byte) {
	chunk := Clone(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ring.Write(chunk)
	s.last = time.Now()
	for sub := range s.subs {
		select {
		case sub.Out <- chunk:
		default:
		}
	}
}

// markExited records the exit and closes Done. The caller captures the screen
// first.
func (s *Session) markExited(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exited {
		return
	}
	s.exited = true
	t := time.Now()
	s.meta.ExitedAt = t
	s.meta.ExitCode = &code
	s.closeDoneLocked()
}

func clampSize(cols, rows int) (int, int) {
	if cols < 2 {
		cols = defaultCols
	}
	if cols > 500 {
		cols = 500
	}
	if rows < 2 {
		rows = defaultRows
	}
	if rows > 300 {
		rows = 300
	}
	return cols, rows
}
