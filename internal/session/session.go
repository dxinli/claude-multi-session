// Package session owns Session policy: lifecycle, tmux interaction, the Attach
// PTY, Live Output capture, Replay and metadata.
package session

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/dxinli/claude-multi-session/internal/hooks"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

// Logger is the small logging surface used by the manager.
type Logger interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
}

// Activity is the realtime state of a Session's current turn, derived from
// hooks. It is in memory only: after a service restart it is unknown until the
// next hook event arrives. 需要你 is set by the PermissionRequest hook in #25;
// #24 defines the value and the SetActivity hook point but never sets it.
type Activity string

const (
	// ActivityRunning means the Session is working or waiting for the next
	// prompt.
	ActivityRunning Activity = "running"
	// ActivityNeedsYou means claude is waiting for the user (approval in #25).
	ActivityNeedsYou Activity = "needs_you"
	// ActivityDone means the last turn finished (Stop/SubagentStop).
	ActivityDone Activity = "done"
)

// State is the Session State exposed to clients.
type State string

const (
	StateRunning  State = "running"
	StateAttached State = "attached"
	StateExited   State = "exited"
)

// Meta is the Session metadata. It is persisted in sessions.json.
type Meta struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Cwd             string `json:"cwd"`
	Tool            string `json:"tool"`
	ClaudeSessionID string `json:"claudeSessionId"`
	Command         string `json:"command,omitempty"`
	// PermissionMode and Model are the initial claude flags chosen when the
	// Session was created. They survive a restart, which starts claude with the
	// same choices.
	PermissionMode string    `json:"permissionMode,omitempty"`
	Model          string    `json:"model,omitempty"`
	CreatedAt      time.Time `json:"createdAt"`
	Cols           int       `json:"cols"`
	Rows           int       `json:"rows"`
	ExitCode       *int      `json:"exitCode,omitempty"`
	ExitedAt       time.Time `json:"exitedAt,omitempty"`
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
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Cwd            string    `json:"cwd"`
	PermissionMode string    `json:"permissionMode,omitempty"`
	Model          string    `json:"model,omitempty"`
	State          State     `json:"state"`
	CreatedAt      time.Time `json:"createdAt"`
	LastOutputAt   time.Time `json:"lastOutputAt"`
	ExitCode       *int      `json:"exitCode,omitempty"`
	Cols           int       `json:"cols"`
	Rows           int       `json:"rows"`
	// ClaudeSessionID lets the page say whether a close can be resumed. It is
	// empty for an adopted Session with no recoverable conversation.
	ClaudeSessionID string `json:"claudeSessionId,omitempty"`
	// Adopted marks an Adopted Session, which has no conversation to resume.
	Adopted bool `json:"adopted,omitempty"`
	// Trusted reports whether Claude Code has accepted the workspace trust
	// dialog for Cwd. Hooks do not run before that, so the page explains it.
	Trusted bool `json:"trusted"`
	// Activity is running/needs_you/done while hooks are delivering events; it
	// is empty for a Session that has not reported yet.
	Activity Activity `json:"activity,omitempty"`
	// HooksActive is true once any hook event has been received. Settings may
	// be written without a SessionStart yet (unknown); false covers both.
	HooksActive bool `json:"hooksActive"`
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

	// activity and liveItems are the in-memory hook state. They are not
	// persisted: after a service restart they start empty and rebuild from the
	// next events (the Transcript remains the durable history).
	activity    Activity
	hooksActive bool
	liveItems   []transcript.Item
	liveSeq     int64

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

// Activity returns the current realtime Activity.
func (s *Session) Activity() Activity {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activity
}

// SetActivity changes the Activity. The PermissionRequest hook in #25 calls
// this with ActivityNeedsYou; #24 only sets running and done from hooks.
func (s *Session) SetActivity(a Activity) {
	s.mu.Lock()
	s.activity = a
	s.mu.Unlock()
}

// MarkHooksActive records that a hook event reached this Session without
// deriving Activity from it. The PermissionRequest handler uses it: the event's
// own kind carries no Activity meaning, the pending card does.
func (s *Session) MarkHooksActive() {
	s.mu.Lock()
	s.hooksActive = true
	s.mu.Unlock()
}

// rebindClaudeSession points this Session at the conversation it now runs as.
// Claude Code's /clear starts a new transcript under a new Session ID while the
// tmux pane and hook endpoint stay the same; live hook items belong to the
// cleared conversation and must not leak into the new Timeline.
func (s *Session) rebindClaudeSession(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.meta.ClaudeSessionID = id
	s.liveItems = nil
	s.liveSeq = 0
}

// LiveItems returns a copy of the hook-derived Timeline items that have not
// been reconciled against the Transcript yet.
func (s *Session) LiveItems() []transcript.Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]transcript.Item(nil), s.liveItems...)
}

// ApplyHook records one hook event and returns the resulting Activity. It only
// mutates in-memory state and is cheap: the HTTP handler answers before any
// blocking work could stall claude.
func (s *Session) ApplyHook(ev hooks.Event) Activity {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooksActive = true

	switch ev.Kind {
	case "SessionStart":
		s.activity = ActivityRunning
	case "UserPromptSubmit":
		s.activity = ActivityRunning
		if text := strings.TrimSpace(ev.Prompt); text != "" {
			s.appendLiveLocked(transcript.Item{
				Kind:      "message",
				Role:      "user",
				Text:      ev.Prompt,
				Offset:    s.nextLiveOffsetLocked(),
				Timestamp: nowTimestamp(),
			})
		}
	case "PreToolUse":
		// Tool events only update the card. They must not set the Activity:
		// PreToolUse is an async command hook and can arrive after
		// PostToolUse or Stop, which would undo 完成/需要你.
		s.upsertToolLocked(ev, "running", "", false)
	case "PostToolUse":
		result, truncated := ev.ResultText()
		s.upsertToolLocked(ev, "ok", result, truncated)
	case "PostToolUseFailure":
		result, truncated := ev.ResultText()
		s.upsertToolLocked(ev, "error", result, truncated)
	case "Stop", "SubagentStop":
		s.activity = ActivityDone
	case "SessionEnd":
		s.activity = ActivityDone
		text := "会话已结束"
		if ev.Reason != "" {
			text += "（" + ev.Reason + "）"
		}
		s.appendLiveLocked(transcript.Item{
			Kind:      "notice",
			Level:     "info",
			Text:      text,
			Offset:    s.nextLiveOffsetLocked(),
			Timestamp: nowTimestamp(),
		})
	default:
		// Unknown events still prove hooks are active; leave the Activity as it
		// was rather than guessing.
	}
	s.trimLiveItemsLocked()
	return s.activity
}

func (s *Session) appendLiveLocked(item transcript.Item) {
	s.liveItems = append(s.liveItems, item)
}

// upsertToolLocked updates a live Tool Card by tool_use_id, or appends one.
// The Transcript later replaces it through MergeLive. A late async PreToolUse
// may arrive after the result, so a running status never downgrades an ok/error
// card; name/input are still merged.
func (s *Session) upsertToolLocked(ev hooks.Event, status, result string, truncated bool) {
	for i := range s.liveItems {
		it := &s.liveItems[i]
		if it.Kind != "tool" || ev.ToolUseID == "" || it.ID != ev.ToolUseID {
			continue
		}
		if ev.ToolName != "" {
			it.Name = ev.ToolName
		}
		if len(ev.ToolInput) > 0 {
			it.Input = ev.ToolInput
		}
		if toolStatusRank(status) >= toolStatusRank(it.Status) {
			it.Status = status
			if result != "" {
				it.Result = result
			}
			it.Truncated = it.Truncated || truncated
		}
		return
	}
	s.liveItems = append(s.liveItems, transcript.Item{
		ID:        ev.ToolUseID,
		Kind:      "tool",
		Name:      ev.ToolName,
		Input:     ev.ToolInput,
		Result:    result,
		Status:    status,
		Truncated: truncated,
		Offset:    s.nextLiveOffsetLocked(),
		Timestamp: nowTimestamp(),
	})
}

// toolStatusRank orders tool card states so a running event cannot reopen a
// completed or failed card.
func toolStatusRank(status string) int {
	switch status {
	case "ok", "error":
		return 2
	case "running":
		return 1
	default:
		return 0
	}
}

// maxLiveItems bounds the per-Session live Timeline. Items are reconciled
// against the Transcript on the next poll; keeping only the newest events keeps
// memory and /timeline responses bounded for a long-lived Session.
const maxLiveItems = 200

func (s *Session) trimLiveItemsLocked() {
	extra := len(s.liveItems) - maxLiveItems
	if extra <= 0 {
		return
	}
	kept := make([]transcript.Item, maxLiveItems)
	copy(kept, s.liveItems[extra:])
	s.liveItems = kept
}

// nextLiveOffsetLocked returns a monotonically increasing offset that sorts
// after Transcript byte offsets. Milliseconds keep it within JavaScript's safe
// integer range while the sequence distinguishes events in the same
// millisecond.
func (s *Session) nextLiveOffsetLocked() int64 {
	s.liveSeq++
	return time.Now().UnixMilli()*1000 + s.liveSeq%1000
}

func nowTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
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
	// one from the previous process. Hook state belongs to the old turn.
	s.settingsPath = ""
	s.activity = ""
	s.hooksActive = false
	s.liveItems = nil
	s.liveSeq = 0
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
		ID:              s.meta.ID,
		Name:            s.meta.Name,
		Cwd:             s.meta.Cwd,
		PermissionMode:  s.meta.PermissionMode,
		Model:           s.meta.Model,
		State:           state,
		CreatedAt:       s.meta.CreatedAt,
		LastOutputAt:    s.last,
		Cols:            s.meta.Cols,
		Rows:            s.meta.Rows,
		ClaudeSessionID: s.meta.ClaudeSessionID,
		// An adopted Session whose conversation ID was recovered from the
		// pane command is no longer conversation-less: it can resume.
		Adopted:     s.meta.TmuxName != "" && s.meta.ClaudeSessionID == "",
		Activity:    s.activity,
		HooksActive: s.hooksActive,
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

// ExitCode returns 0 while the Session is running, the recorded code after it
// exits. The Attach WebSocket uses it for the final frame.
func (s *Session) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.meta.ExitCode != nil {
		return *s.meta.ExitCode
	}
	return 0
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
