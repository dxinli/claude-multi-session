// Package terminal owns plain shell terminals: tmux panes that run the user's
// login shell instead of claude. They share the Attach PTY and Live Output
// plumbing with a Session but have no hooks, Transcript, Activity or resume.
package terminal

import (
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/dxinli/claude-multi-session/internal/session"
)

// ErrNotFound means no Terminal has that ID.
var ErrNotFound = errors.New("终端不存在")

// defaultSize mirrors the Session defaults; the page fits the real grid.
const (
	defaultCols = 120
	defaultRows = 36
	defaultRing = 1024 * 1024
	// subscriberBuffer is the number of output chunks buffered per Attach.
	subscriberBuffer = 256
)

// Meta is the persisted Terminal metadata.
type Meta struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Cwd       string    `json:"cwd"`
	CreatedAt time.Time `json:"createdAt"`
	Cols      int       `json:"cols"`
	Rows      int       `json:"rows"`
	ExitCode  *int      `json:"exitCode,omitempty"`
	ExitedAt  time.Time `json:"exitedAt,omitempty"`
}

// Info is the API view of a Terminal.
type Info struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Cwd          string    `json:"cwd"`
	State        string    `json:"state"`
	CreatedAt    time.Time `json:"createdAt"`
	LastOutputAt time.Time `json:"lastOutputAt"`
	ExitCode     *int      `json:"exitCode,omitempty"`
	Cols         int       `json:"cols"`
	Rows         int       `json:"rows"`
}

// Terminal is one shell pane: metadata, Attach PTY, capture FIFO, replay ring
// and subscribers.
type Terminal struct {
	mgr *Manager

	meta        Meta
	exited      bool
	closed      bool
	monitorStop bool

	ring   *session.Ring
	subs   map[*session.Subscriber]struct{}
	exitCh chan struct{}
	last   time.Time

	ptyFile    *os.File
	attachCmd  *exec.Cmd
	attachDone chan struct{}
	pipeFile   *os.File
	pipe       string
}

func newTerminal(m *Manager, meta Meta) *Terminal {
	return &Terminal{
		mgr:  m,
		meta: meta,
		ring: session.NewRing(m.opts.RingSize),
		subs: make(map[*session.Subscriber]struct{}),
	}
}

// TmuxName is the tmux session name. The cmst_ prefix keeps Terminal tmux
// sessions out of the Session reconcile's cms_* adoption path.
func (t *Terminal) TmuxName() string { return "cmst_" + t.meta.ID }

// Meta returns a copy of the metadata.
func (t *Terminal) Meta() Meta {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	return t.meta
}

// Info returns the API view. State is running until the shell exits.
func (t *Terminal) Info() Info {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	state := "running"
	if t.exited {
		state = "exited"
	}
	return Info{
		ID:           t.meta.ID,
		Name:         t.meta.Name,
		Cwd:          t.meta.Cwd,
		State:        state,
		CreatedAt:    t.meta.CreatedAt,
		LastOutputAt: t.last,
		ExitCode:     t.meta.ExitCode,
		Cols:         t.meta.Cols,
		Rows:         t.meta.Rows,
	}
}

// ExitCode returns 0 for a running Terminal, the shell's code after exit.
func (t *Terminal) ExitCode() int {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	if t.meta.ExitCode != nil {
		return *t.meta.ExitCode
	}
	return 0
}

// Subscribe registers an Attach and returns the replay snapshot atomically.
func (t *Terminal) Subscribe() (*session.Subscriber, []byte) {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	sub := &session.Subscriber{Out: make(chan []byte, subscriberBuffer)}
	t.subs[sub] = struct{}{}
	return sub, t.ring.Snapshot()
}

// Unsubscribe removes an Attach.
func (t *Terminal) Unsubscribe(sub *session.Subscriber) {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	delete(t.subs, sub)
}

// WriteInput sends bytes to the Attach PTY.
func (t *Terminal) WriteInput(b []byte) error {
	t.mgr.mu.Lock()
	pt := t.ptyFile
	closed := t.closed
	t.mgr.mu.Unlock()
	if closed || pt == nil {
		return errors.New("终端未连接")
	}
	_, err := pt.Write(b)
	return err
}

// Resize changes the Attach PTY size; tmux follows its attached client.
func (t *Terminal) Resize(cols, rows int) error {
	cols, rows = clampSize(cols, rows)
	t.mgr.mu.Lock()
	pt := t.ptyFile
	closed := t.closed
	t.meta.Cols = cols
	t.meta.Rows = rows
	t.mgr.mu.Unlock()
	if !closed && pt != nil {
		if err := resizePTY(pt, cols, rows); err != nil {
			return err
		}
	}
	t.mgr.persist()
	return nil
}

// Done closes when the shell exits or the Terminal is closed.
func (t *Terminal) Done() <-chan struct{} {
	t.mgr.mu.Lock()
	defer t.mgr.mu.Unlock()
	if t.exitCh == nil {
		t.exitCh = make(chan struct{})
	}
	return t.exitCh
}

func (t *Terminal) closeDoneLocked() {
	if t.exitCh != nil {
		select {
		case <-t.exitCh:
		default:
			close(t.exitCh)
		}
	}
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
