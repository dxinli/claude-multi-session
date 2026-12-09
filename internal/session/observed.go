package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/dxinli/claude-multi-session/internal/transcript"
)

// Errors returned by Observed Session operations. The server maps them to
// 404/400/409 respectively.
var (
	// ErrObservedNotFound means no Observed Session has that Claude Session ID,
	// or its transcript has disappeared.
	ErrObservedNotFound = errors.New("观察会话不存在")
	// ErrObservedCwd means the transcript has no usable Working Directory.
	ErrObservedCwd = errors.New("观察会话缺少可用的工作目录")
	// ErrObservedResumed means this Claude Session ID already backs a Managed
	// Session.
	ErrObservedResumed = errors.New("该观察会话已被接管")
)

const (
	// ObservedActiveWindow is how recent a transcript's file modification time
	// must be for an Observed Session to be shown as active. It is a hint used
	// for the takeover risk warning, never a truth about whether a process is
	// still running.
	ObservedActiveWindow = 2 * time.Minute

	// observedRefreshDebounce coalesces filesystem events. A Claude turn writes
	// many transcript chunks; without this, every chunk would trigger a sweep.
	observedRefreshDebounce = time.Second
)

// observedPollInterval is the fallback rescan period when filesystem events are
// missed or unavailable. It is a variable so a test can shorten it.
var observedPollInterval = 10 * time.Second

// ObservedInfo is an external Claude Code session the manager can read but does
// not own. It has no Attach PTY and no tmux session; its only writable path is
// an explicit --resume into a new Managed Session.
type ObservedInfo struct {
	ClaudeSessionID string    `json:"claudeSessionId"`
	Cwd             string    `json:"cwd"`
	Name            string    `json:"name,omitempty"`
	Slug            string    `json:"slug,omitempty"`
	UpdatedAt       time.Time `json:"updatedAt"`
	Active          bool      `json:"active"`
	Size            int64     `json:"size,omitempty"`
}

// observedCache holds the last scan of the projects directory. Scanning reads
// only the head and tail of each transcript, so it is cheap, but a cache still
// keeps a browser refresh from turning into a filesystem sweep.
type observedCache struct {
	projectsDir  string
	activeWindow time.Duration

	refreshMu sync.Mutex
	mu        sync.Mutex
	files     []transcript.ObservedFile
	scanned   bool
}

func (c *observedCache) refresh() error {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	// Reuse the previous scan's parsed Cwd/Name for files whose path, mtime and
	// size did not change. Only changed files are opened, so a sweep over an
	// idle corpus is just a stat pass.
	prev := c.snapshot()
	files, err := transcript.ScanWithPrevious(c.projectsDir, prev)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.files = files
	c.scanned = true
	c.mu.Unlock()
	return nil
}

func (c *observedCache) ensure() {
	c.mu.Lock()
	scanned := c.scanned
	c.mu.Unlock()
	if scanned {
		return
	}
	_ = c.refresh()
}

func (c *observedCache) snapshot() []transcript.ObservedFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]transcript.ObservedFile, len(c.files))
	copy(out, c.files)
	return out
}

// initObserved prepares the Observed Session cache for this Manager's projects
// directory. It performs no I/O and starts no goroutine.
func (m *Manager) initObserved() {
	if m.opts.ProjectsDir == "" {
		m.observed = nil
		return
	}
	m.observed = &observedCache{
		projectsDir:  m.opts.ProjectsDir,
		activeWindow: ObservedActiveWindow,
	}
}

// RefreshObserved rescans the projects directory now. API handlers and tests
// use it to drive the cache deterministically; the watcher calls it as well.
func (m *Manager) RefreshObserved() error {
	if m.observed == nil {
		return nil
	}
	return m.observed.refresh()
}

// StartObserved starts the filesystem watcher and the polling fallback. It is
// separate from NewManager so tests that only need the pure Scan seam do not
// start goroutines.
func (m *Manager) StartObserved() {
	m.observedStartOnce.Do(func() {
		if m.observed == nil {
			return
		}
		go m.observeLoop()
	})
}

func (m *Manager) stopObserved() {
	m.observedStopOnce.Do(func() {
		if m.observedStop != nil {
			close(m.observedStop)
		}
	})
}

// observeLoop keeps the cache fresh. fsnotify events are the fast path; the
// ticker is the fallback for events the watcher misses (for example a project
// directory created before it was watched). File events are coalesced with a
// short debounce so a burst of transcript chunks causes one sweep, not one per
// chunk. The loop is single-threaded, so at most one scan runs at a time. The
// transcript is never treated as a realtime bus: a slow rescan only delays the
// next list, it does not block any Session.
func (m *Manager) observeLoop() {
	ticker := time.NewTicker(observedPollInterval)
	defer ticker.Stop()

	w, err := fsnotify.NewWatcher()
	if err != nil {
		m.opts.Logger.Error("启动 Transcript 文件监听失败，改用轮询", "err", err)
	} else {
		defer w.Close()
	}
	m.addObservedWatches(w)
	_ = m.RefreshObserved()
	m.addObservedWatches(w)

	var events <-chan fsnotify.Event
	var errs <-chan error
	if w != nil {
		events = w.Events
		errs = w.Errors
	}

	var debounce *time.Timer
	var debounceC <-chan time.Time
	defer func() {
		if debounce != nil {
			debounce.Stop()
		}
	}()
	schedule := func() {
		if debounce == nil {
			debounce = time.NewTimer(observedRefreshDebounce)
			debounceC = debounce.C
			return
		}
		if !debounce.Stop() {
			select {
			case <-debounce.C:
			default:
			}
		}
		debounce.Reset(observedRefreshDebounce)
	}

	for {
		select {
		case <-m.observedStop:
			return
		case <-ticker.C:
			if err := m.RefreshObserved(); err != nil {
				m.opts.Logger.Error("重新扫描观察会话失败", "err", err)
			}
			m.addObservedWatches(w)
		case <-debounceC:
			debounce = nil
			debounceC = nil
			if err := m.RefreshObserved(); err != nil {
				m.opts.Logger.Error("重新扫描观察会话失败", "err", err)
			}
			m.addObservedWatches(w)
		case ev, ok := <-events:
			if !ok {
				events = nil
				errs = nil
				continue
			}
			if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Remove|fsnotify.Rename) != 0 {
				schedule()
			}
		case _, ok := <-errs:
			if !ok {
				events = nil
				errs = nil
			}
		}
	}
}

// addObservedWatches watches the projects directory and each project directory
// under it. Watching the root catches new project directories; watching each
// project directory catches transcript creates and appends. New project
// directories are picked up on the next refresh+add pass.
func (m *Manager) addObservedWatches(w *fsnotify.Watcher) {
	if w == nil || m.observed == nil || m.observed.projectsDir == "" {
		return
	}
	// Add errors are ignored: a missing directory is normal at startup and the
	// polling fallback will try again later. Adding an already watched path is
	// harmless.
	_ = w.Add(m.observed.projectsDir)
	for _, f := range m.observed.snapshot() {
		if f.Path != "" {
			_ = w.Add(filepath.Dir(f.Path))
		}
	}
}

// Observed returns the external sessions that are not managed, newest first
// within each Working Directory. A managed Session's Claude Session ID is
// excluded, which is also how a resume takeover disappears from this list.
func (m *Manager) Observed() []ObservedInfo {
	c := m.observed
	if c == nil {
		return []ObservedInfo{}
	}
	c.ensure()
	files := c.snapshot()

	m.mu.Lock()
	managed := make(map[string]bool, len(m.sessions))
	for _, s := range m.sessions {
		if id := s.Meta().ClaudeSessionID; id != "" {
			managed[id] = true
		}
	}
	m.mu.Unlock()

	now := time.Now()
	out := make([]ObservedInfo, 0, len(files))
	for _, f := range files {
		if managed[f.SessionID] {
			continue
		}
		out = append(out, ObservedInfo{
			ClaudeSessionID: f.SessionID,
			Cwd:             f.Cwd,
			Name:            f.Name,
			Slug:            f.Slug,
			UpdatedAt:       f.UpdatedAt,
			Active:          now.Sub(f.UpdatedAt) <= c.activeWindow,
			Size:            f.Size,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cwd != out[j].Cwd {
			return out[i].Cwd < out[j].Cwd
		}
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ClaudeSessionID < out[j].ClaudeSessionID
	})
	return out
}

// fileByID returns the raw scan entry for a Claude Session ID, even when the
// manager has since taken it over. Callers that must honor the managed
// exclusion use Observed instead.
func (c *observedCache) fileByID(sessionID string) (transcript.ObservedFile, bool) {
	for _, f := range c.snapshot() {
		if f.SessionID == sessionID {
			return f, true
		}
	}
	return transcript.ObservedFile{}, false
}

// ObservedTimeline reads one page of an Observed Session's Transcript. Unlike a
// managed Session's Timeline, an unknown ID or a missing file is an error: the
// caller asked about a specific external session, so a 404 is more honest than
// an empty page.
func (m *Manager) ObservedTimeline(claudeSessionID string, limit int, before int64) (transcript.Timeline, error) {
	if m.observed == nil {
		return transcript.Timeline{}, ErrObservedNotFound
	}
	var info ObservedInfo
	found := false
	for _, o := range m.Observed() {
		if o.ClaudeSessionID == claudeSessionID {
			info, found = o, true
			break
		}
	}
	if !found {
		return transcript.Timeline{}, ErrObservedNotFound
	}

	path := ""
	if f, ok := m.observed.fileByID(claudeSessionID); ok && fileExists(f.Path) {
		// The scan already picked the newest file when duplicates exist.
		path = f.Path
	}
	if path == "" {
		p, err := transcript.Locate(m.opts.ProjectsDir, info.Cwd, claudeSessionID)
		if err != nil {
			return transcript.Timeline{}, ErrObservedNotFound
		}
		path = p
	}
	tl, err := transcript.Read(path, limit, before)
	if err != nil {
		return transcript.Timeline{}, ErrObservedNotFound
	}
	tl.SessionID = claudeSessionID
	if tl.Cwd == "" {
		tl.Cwd = info.Cwd
	}
	return tl, nil
}

// ResumeObserved turns an Observed Session into a new Managed Session in the
// observed Working Directory, with the pane resuming the same Claude Session
// ID. The action is explicit: nothing is taken over until this is called.
func (m *Manager) ResumeObserved(ctx context.Context, claudeSessionID, name string) (*Session, error) {
	if !validClaudeSessionID(claudeSessionID) {
		return nil, ErrObservedNotFound
	}
	c := m.observed
	if c == nil {
		return nil, ErrObservedNotFound
	}
	// Rescan so a transcript written moments ago is found and one that moved
	// (worktree / cd) is resumed from its current file.
	_ = c.refresh()
	f, ok := c.fileByID(claudeSessionID)
	if !ok {
		return nil, ErrObservedNotFound
	}
	if f.Cwd == "" {
		return nil, ErrObservedCwd
	}
	st, err := os.Stat(f.Cwd)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("%w: %s", ErrObservedCwd, f.Cwd)
	}
	if !fileExists(f.Path) {
		if _, err := transcript.Locate(m.opts.ProjectsDir, f.Cwd, claudeSessionID); err != nil {
			return nil, ErrObservedNotFound
		}
	}
	return m.CreateResumed(ctx, name, f.Cwd, claudeSessionID)
}

func validClaudeSessionID(id string) bool {
	return id != "" && id != "." && id != ".." &&
		filepath.Base(id) == id && !strings.ContainsAny(id, `/\`)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}
