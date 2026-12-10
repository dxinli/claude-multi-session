package session

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dxinli/claude-multi-session/internal/claude"
	"github.com/dxinli/claude-multi-session/internal/hooks"
	"github.com/dxinli/claude-multi-session/internal/tmux"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

const (
	defaultCols     = 120
	defaultRows     = 36
	defaultRingSize = 1024 * 1024
)

// maintenanceInterval is how often a running service prunes expired exited
// Sessions; Reconcile also prunes once at startup. It is a variable so a test can
// shorten it.
var maintenanceInterval = time.Hour

// ErrNotFound means no Session has that ID.
var ErrNotFound = errors.New("会话不存在")

// ErrNotExited means Restart was asked to restart a Session that is still
// running. Only an exited Session can be restarted: its tmux session and Attach
// PTY are already gone.
var ErrNotExited = errors.New("会话尚未退出，只有已退出的会话可以重启")

// ErrNoConversation means Restart was asked to resume an Adopted Session, whose
// Claude Session ID is unknown because its process was not started with metadata.
var ErrNoConversation = errors.New("该会话是收养的，没有可恢复的对话；请选择新对话")

// ErrClaudeSessionInUse means the Claude Session ID already backs another
// Managed Session. Two tmux panes resuming the same transcript concurrently
// would corrupt its append log.
var ErrClaudeSessionInUse = errors.New("该 Claude Session 已被其他会话使用")

// ErrInvalidClaudeSessionID means a SessionStart hook reported a value that is
// not a Claude Session ID. The Session keeps its previous conversation.
var ErrInvalidClaudeSessionID = errors.New("Claude Session ID 格式无效")

// Options configure a Manager. Tests supply a PaneCommand that runs a stub
// program instead of claude.
type Options struct {
	Runner   *tmux.Runner
	StateDir string
	Logger   Logger
	Cols     int
	Rows     int
	RingSize int
	// ClaudePath is the resolved claude executable. When empty, Create resolves
	// it on its own.
	ClaudePath string
	// PaneCommand builds the tmux pane command for a new Session. When nil the
	// real claude command is used.
	PaneCommand func(*Session) string
	// ProjectsDir is where Claude Code writes transcripts. It defaults to
	// ~/.claude/projects; tests point it at fixture directories.
	ProjectsDir string
	// HookBaseURL is the loopback service root the per-session hook settings
	// point at, for example http://127.0.0.1:4281. Empty disables hook
	// settings: the Session still runs, but without --settings.
	HookBaseURL string
	// SettingsDir is where per-session settings files are written. It
	// defaults to <StateDir>/settings; tests inject a known directory.
	SettingsDir string
	// TrustReader reports whether Claude Code trusts a Working Directory.
	// It defaults to reading ~/.claude.json; tests inject a map.
	TrustReader func(cwd string) bool
	// SessionIDFromProcess recovers a Claude Session ID from a pane PID when
	// adopting a tmux session whose metadata was lost. It defaults to reading
	// /proc; tests inject a function.
	SessionIDFromProcess func(pid int) string
}

// Manager owns all Sessions and their metadata.
type Manager struct {
	mu         sync.Mutex
	opts       Options
	sessions   map[string]*Session
	metaPath   string
	closed     map[string]ClosedInfo
	closedPath string
	// closing holds Sessions that Close is shutting down, so a name stays taken
	// until the tmux kill finishes and metadata is removed. The guarded check
	// and mark under m.mu makes concurrent Closes of one Session fail fast.
	closing map[string]bool
	// maintainStop is closed by Shutdown to stop the periodic prune.
	maintainOnce sync.Once
	maintainStop chan struct{}
}

// NewManager creates the state directory and restores the persisted Session
// metadata.
//
// Restored Sessions start as exited. Reconnect calls Reconcile, which brings each
// Session in line with its tmux session (reconnect, mark exited, adopt orphans)
// and prunes old exits; until then the list may not reflect the tmux server.
func NewManager(opts Options) (*Manager, error) {
	if opts.Runner == nil {
		opts.Runner = &tmux.Runner{}
	}
	if opts.Logger == nil {
		opts.Logger = discardLogger{}
	}
	if opts.Cols == 0 {
		opts.Cols = defaultCols
	}
	if opts.Rows == 0 {
		opts.Rows = defaultRows
	}
	if opts.RingSize == 0 {
		opts.RingSize = defaultRingSize
	}
	if opts.StateDir == "" {
		return nil, errors.New("缺少状态目录")
	}
	if opts.ProjectsDir == "" {
		opts.ProjectsDir = transcript.DefaultProjectsDir()
	}
	if err := os.MkdirAll(opts.StateDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(opts.StateDir, "pipes"), 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(settingsDirFor(opts), 0o700); err != nil {
		return nil, err
	}

	m := &Manager{
		opts:       opts,
		sessions:   make(map[string]*Session),
		metaPath:   filepath.Join(opts.StateDir, "sessions.json"),
		closed:     make(map[string]ClosedInfo),
		closedPath: closedPathFor(opts.StateDir),
		closing:    make(map[string]bool),
	}
	m.load()
	m.loadClosed()
	return m, nil
}

// CreateOptions are the page's choices for a new Session. PermissionMode and
// Model are passed to claude at startup and kept in metadata for restarts.
type CreateOptions struct {
	Name           string
	Cwd            string
	PermissionMode string
	Model          string
}

// Create validates cwd, picks a unique Session Name, and starts the Session.
//
// A new Session first tries the requested name, or the Working Directory's base
// name, as-is; if that name belongs to a Session that has not exited, a numeric
// suffix is added. Names of exited Sessions are reusable.
func (m *Manager) Create(ctx context.Context, name, cwd string) (*Session, error) {
	return m.CreateWithOptions(ctx, CreateOptions{Name: name, Cwd: cwd})
}

// CreateWithOptions is Create with the initial permission mode and model from
// the New Session dialog.
func (m *Manager) CreateWithOptions(ctx context.Context, opts CreateOptions) (*Session, error) {
	if err := validateLaunchOptions(opts.PermissionMode, opts.Model); err != nil {
		return nil, err
	}
	return m.create(ctx, opts, newID(), false)
}

// CreateResumed creates a Managed Session that continues an existing Claude
// conversation. The Claude Session ID is kept in metadata, so a later
// restart-with-resume continues it and a new conversation still gets a fresh
// one. Name uniqueness is exactly Create's rule.
func (m *Manager) CreateResumed(ctx context.Context, name, cwd, claudeSessionID string) (*Session, error) {
	return m.CreateResumedWithOptions(ctx, CreateOptions{Name: name, Cwd: cwd}, claudeSessionID)
}

// CreateResumedWithOptions is CreateResumed with startup options.
func (m *Manager) CreateResumedWithOptions(ctx context.Context, opts CreateOptions, claudeSessionID string) (*Session, error) {
	if strings.TrimSpace(claudeSessionID) == "" {
		return nil, errors.New("缺少 Claude Session ID")
	}
	if err := validateLaunchOptions(opts.PermissionMode, opts.Model); err != nil {
		return nil, err
	}
	return m.create(ctx, opts, claudeSessionID, true)
}

// validateLaunchOptions rejects values the TUI cannot accept. The permission
// names are the ones claude documents for --permission-mode; "default" is an
// alias for "manual" kept for older callers.
func validateLaunchOptions(mode, model string) error {
	switch mode {
	case "", "manual", "default", "acceptEdits", "auto", "plan", "dontAsk", "bypassPermissions":
	default:
		return fmt.Errorf("未知权限模式: %s", mode)
	}
	if strings.ContainsAny(model, "\r\n\x00") {
		return errors.New("模型名不能包含换行或 NUL")
	}
	if len(model) > 200 {
		return errors.New("模型名过长")
	}
	return nil
}

// create is the shared implementation of the Create variants.
func (m *Manager) create(ctx context.Context, opts CreateOptions, claudeSessionID string, resume bool) (*Session, error) {
	name, cwd := opts.Name, opts.Cwd
	mode := opts.PermissionMode
	if mode == "default" {
		mode = "manual"
	}
	if strings.TrimSpace(cwd) == "" {
		return nil, errors.New("必须指定工作目录")
	}
	st, err := os.Stat(cwd)
	if err != nil {
		return nil, fmt.Errorf("工作目录不可访问: %s", cwd)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("工作目录不是目录: %s", cwd)
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, err
	}

	claudePath := ""
	if m.opts.PaneCommand == nil {
		claudePath = m.opts.ClaudePath
		if claudePath == "" {
			claudePath, err = claude.ResolvePath("")
			if err != nil {
				return nil, err
			}
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	// A Claude Session ID can back only one Managed Session: two tmux panes
	// resuming the same transcript concurrently would corrupt its append log.
	if resume {
		for _, other := range m.sessions {
			if other.Meta().ClaudeSessionID == claudeSessionID {
				return nil, ErrClaudeSessionInUse
			}
		}
	}

	base := strings.TrimSpace(name)
	if base == "" {
		base = filepath.Base(abs)
	}
	taken := m.liveNamesLocked()
	for id := range m.closing {
		if s, ok := m.sessions[id]; ok {
			taken = append(taken, s.Meta().Name)
		}
	}
	now := time.Now()
	meta := Meta{
		ID:              newID(),
		Name:            UniqueName(base, taken),
		Cwd:             abs,
		Tool:            "claude",
		ClaudeSessionID: claudeSessionID,
		PermissionMode:  mode,
		Model:           strings.TrimSpace(opts.Model),
		CreatedAt:       now,
		Cols:            m.opts.Cols,
		Rows:            m.opts.Rows,
	}
	s := newSession(m, meta)
	s.claudePath = claudePath
	s.resume = resume
	s.ring = NewRing(m.opts.RingSize)
	m.ensureHookSettings(s)

	if err := m.startSession(ctx, s); err != nil {
		s.cleanupFailed()
		return nil, err
	}
	m.sessions[meta.ID] = s
	m.persistLocked()
	return s, nil
}

// sessionIDFromProcess uses the injected recovery function in tests, and the
// /proc reader in production.
func (m *Manager) sessionIDFromProcess(pid int) string {
	if m.opts.SessionIDFromProcess != nil {
		return m.opts.SessionIDFromProcess(pid)
	}
	return claudeSessionIDFromProcess(pid)
}

// liveNamesLocked returns the Session Names that a new Session cannot reuse:
// every Session that has not exited. The caller holds m.mu.
func (m *Manager) liveNamesLocked() []string {
	taken := make([]string, 0, len(m.sessions))
	for _, s := range m.sessions {
		name := s.Meta().Name
		if s.hasExited() {
			continue
		}
		taken = append(taken, name)
	}
	return taken
}

// Rename changes a Session's name. The name must be non-empty and unique among
// Sessions that have not exited; renaming to the current name is a no-op.
func (m *Manager) Rename(id, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return ErrNotFound
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("会话名不能为空")
	}
	current := s.Meta().Name
	if current == name {
		return nil
	}
	for _, other := range m.liveNamesLocked() {
		if other == name {
			return fmt.Errorf("会话名已被占用: %s", name)
		}
	}
	for id := range m.closing {
		if other, ok := m.sessions[id]; ok && other.Meta().Name == name {
			return fmt.Errorf("会话名已被占用: %s", name)
		}
	}
	s.setName(name)
	m.persistLocked()
	return nil
}

// Restart starts an exited Session again with the same Session ID, Session Name,
// Working Directory and Terminal Size. A resume restart keeps the Claude Session
// ID, so claude continues the same conversation; a new-conversation restart
// assigns a fresh one and starts empty.
//
// Only an exited Session can be restarted: a running one still owns its tmux
// session and Attach PTY.
func (m *Manager) Restart(ctx context.Context, id string, resume bool) error {
	m.mu.Lock()
	s, ok := m.sessions[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if m.closing[id] {
		m.mu.Unlock()
		return ErrNotFound
	}
	if !s.hasExited() {
		m.mu.Unlock()
		return ErrNotExited
	}
	if resume && s.Meta().ClaudeSessionID == "" {
		m.mu.Unlock()
		return ErrNoConversation
	}
	m.mu.Unlock()

	// The tmux start runs without m.mu, like Close, so a slow claude startup
	// does not block the list. The restarting guard makes a second Restart of the
	// same Session fail instead of starting a duplicate tmux session.
	if !s.beginRestart() {
		return ErrNotExited
	}
	defer s.endRestart()

	claudePath := ""
	if m.opts.PaneCommand == nil {
		var err error
		claudePath = m.opts.ClaudePath
		if claudePath == "" {
			if claudePath, err = claude.ResolvePath(""); err != nil {
				return err
			}
		}
	}
	// A dead pane left by remain-on-exit, or a kill that raced the exit, can keep
	// the old tmux session around; clear it before reusing the name.
	killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	_ = m.opts.Runner.KillSession(killCtx, s.TmuxName())
	cancel()
	s.waitAttach()

	s.prepareRestart(claudePath, resume, m.opts.RingSize)
	m.ensureHookSettings(s)
	if err := m.startSession(ctx, s); err != nil {
		// The old process is gone, so a failed start leaves the Session exited
		// again with no exit code; the user can retry.
		s.cleanupFailed()
		s.markExited(-1)
		m.mu.Lock()
		m.persistLocked()
		m.mu.Unlock()
		return err
	}
	m.mu.Lock()
	m.persistLocked()
	m.mu.Unlock()
	return nil
}

// RebindClaudeSession adopts the conversation a running Session now belongs to.
// Claude Code's /clear continues in a new Session ID and transcript without
// restarting the process, so the hook endpoint still names this managed
// Session. Persisting the new ID makes Timeline read the new transcript and
// keeps a later resume on the conversation the user is actually in.
func (m *Manager) RebindClaudeSession(id, claudeSessionID string) error {
	if !claudeSessionIDPattern.MatchString(claudeSessionID) {
		return ErrInvalidClaudeSessionID
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return ErrNotFound
	}
	for _, other := range m.sessions {
		if other != s && other.Meta().ClaudeSessionID == claudeSessionID {
			return ErrClaudeSessionInUse
		}
	}
	s.rebindClaudeSession(claudeSessionID)
	m.persistLocked()
	return nil
}

// Close stops a Session and forgets it: the tmux session is killed, the Attach
// PTY and capture FIFO are closed, and the metadata is removed, so the name is
// free immediately.
func (m *Manager) Close(ctx context.Context, id string) error {
	// The tmux kill runs without m.mu, so other requests are not blocked. A
	// Session already being closed reports ErrNotFound, so two Closes of the
	// same id do not both detach and kill.
	m.mu.Lock()
	s, ok := m.sessions[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if m.closing[id] {
		m.mu.Unlock()
		return ErrNotFound
	}
	m.closing[id] = true
	meta := s.Meta()
	// The Adopted flag says whether the conversation can be resumed. Close
	// keeps the record so the page can offer resume or a new conversation.
	adopted := s.Info().Adopted
	m.mu.Unlock()
	s.close(ctx)
	m.removeHookSettings(id)
	m.mu.Lock()
	delete(m.sessions, id)
	delete(m.closing, id)
	m.recordClosedLocked(meta, adopted)
	m.persistLocked()
	m.mu.Unlock()
	return nil
}

// List returns all Sessions, oldest first.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s.Info())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Get returns the Session with the given ID.
func (m *Manager) Get(id string) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

// SetHookBaseURL changes the loopback root used by hook settings written from
// now on. The main program sets it before serving; tests set it to the
// httptest address once that is known.
func (m *Manager) SetHookBaseURL(url string) {
	m.mu.Lock()
	m.opts.HookBaseURL = strings.TrimRight(url, "/")
	m.mu.Unlock()
}

// settingsDirFor returns where a Manager with these Options writes settings.
func settingsDirFor(opts Options) string {
	if opts.SettingsDir != "" {
		return opts.SettingsDir
	}
	return filepath.Join(opts.StateDir, "settings")
}

func (m *Manager) settingsDir() string {
	return settingsDirFor(m.opts)
}

// trust reports whether Claude Code trusts cwd.
func (m *Manager) trust(cwd string) bool {
	if m.opts.TrustReader != nil {
		return m.opts.TrustReader(cwd)
	}
	return hooks.WorkspaceTrusted(cwd)
}

// ensureHookSettings writes the Session's per-session settings file and makes
// the pane command inject it. A failure is logged and the Session still starts
// without --settings: hooks are fail-open (ADR-0006), not a precondition for
// running claude.
func (m *Manager) ensureHookSettings(s *Session) string {
	baseURL := m.opts.HookBaseURL
	if baseURL == "" {
		return ""
	}
	s.mu.Lock()
	id := s.meta.ID
	if s.meta.HookToken == "" {
		s.meta.HookToken = newID()
	}
	token := s.meta.HookToken
	s.mu.Unlock()

	path, err := hooks.WriteSettings(m.settingsDir(), id, baseURL, token)
	if err != nil {
		m.opts.Logger.Error("写入 hook settings 失败", "id", id, "err", err)
		return ""
	}
	s.mu.Lock()
	s.settingsPath = path
	s.mu.Unlock()
	return path
}

// removeHookSettings deletes a Session's settings file when the Session is
// closed or pruned. The state directory is the only holder of the token.
func (m *Manager) removeHookSettings(id string) {
	err := os.Remove(filepath.Join(m.settingsDir(), id+".json"))
	if err != nil && !os.IsNotExist(err) {
		m.opts.Logger.Error("删除 hook settings 失败", "id", id, "err", err)
	}
}

// Images returns the newest prompt images on a Session's active branch,
// newest first. An unknown Session is ErrNotFound; a Session without a
// transcript simply has no images.
func (m *Manager) Images(id string, limit int) ([]transcript.PromptImage, error) {
	s, ok := m.Get(id)
	if !ok {
		return nil, ErrNotFound
	}
	meta := s.Meta()
	return transcript.BuildImages(transcript.Options{
		ProjectsDir: m.opts.ProjectsDir,
		Cwd:         meta.Cwd,
		SessionID:   meta.ClaudeSessionID,
		Limit:       limit,
	}), nil
}

// Image returns one prompt image's decoded bytes and media type. The Session
// must still exist and the image must be on its active branch; anything else
// is transcript.ErrImageNotFound.
func (m *Manager) Image(id, imageID string) ([]byte, string, error) {
	s, ok := m.Get(id)
	if !ok {
		return nil, "", ErrNotFound
	}
	meta := s.Meta()
	path, err := transcript.Locate(m.opts.ProjectsDir, meta.Cwd, meta.ClaudeSessionID)
	if err != nil {
		return nil, "", transcript.ErrImageNotFound
	}
	return transcript.ReadImage(path, imageID)
}

// Timeline reads a Session's Transcript and returns one render-ready page.
// A missing transcript is not an error: the page gets an unavailable Timeline
// with a reason. Only an unknown Session returns ErrNotFound.
//
// On the latest page (before == 0) hook events that are not in the Transcript
// yet are merged in: a live Tool Card updates its Transcript card, and the rest
// are returned as LiveItems. Older pages stay pure Transcript so pagination is
// unaffected.
func (m *Manager) Timeline(id string, limit int, before int64) (transcript.Timeline, error) {
	s, ok := m.Get(id)
	if !ok {
		return transcript.Timeline{}, ErrNotFound
	}
	meta := s.Meta()
	tl := transcript.Build(transcript.Options{
		ProjectsDir: m.opts.ProjectsDir,
		Cwd:         meta.Cwd,
		SessionID:   meta.ClaudeSessionID,
		Limit:       limit,
		Before:      before,
	})
	if before == 0 {
		if live := s.LiveItems(); len(live) > 0 {
			tl.Items, tl.LiveItems = transcript.MergeLive(tl.Items, live)
		}
	}
	return tl, nil
}

// StartMaintenance starts the periodic pruning of expired exited Sessions, so a
// long-running service does not keep them until its next restart. Shutdown stops
// it. Reconcile prunes once at startup regardless.
func (m *Manager) StartMaintenance() {
	m.maintainOnce.Do(func() {
		m.maintainStop = make(chan struct{})
		go m.maintain()
	})
}

func (m *Manager) maintain() {
	ticker := time.NewTicker(maintenanceInterval)
	defer ticker.Stop()
	for {
		select {
		case <-m.maintainStop:
			return
		case now := <-ticker.C:
			m.prune(now)
		}
	}
}

// Shutdown detaches every Session from its Attach PTY and FIFO but leaves the
// tmux sessions running.
func (m *Manager) Shutdown() {
	m.maintainOnce.Do(func() {
		if m.maintainStop != nil {
			close(m.maintainStop)
		}
	})
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.Unlock()
	for _, s := range sessions {
		s.detach()
	}
}

// persist rewrites sessions.json from the current Sessions.
func (m *Manager) persist() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.persistLocked()
}

// persistLocked is persist for callers that already hold m.mu.
func (m *Manager) persistLocked() {
	metas := make([]Meta, 0, len(m.sessions))
	for _, s := range m.sessions {
		metas = append(metas, s.Meta())
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].CreatedAt.Before(metas[j].CreatedAt) })
	if err := writeJSONAtomic(m.metaPath, metas); err != nil {
		m.opts.Logger.Error("写 sessions.json 失败", "err", err)
	}
}

func (m *Manager) load() {
	data, err := os.ReadFile(m.metaPath)
	if err != nil {
		return
	}
	var metas []Meta
	if err := json.Unmarshal(data, &metas); err != nil {
		m.opts.Logger.Error("解析 sessions.json 失败", "err", err)
		return
	}
	for _, meta := range metas {
		s := newSession(m, meta)
		s.exited = true
		m.sessions[meta.ID] = s
	}
}

func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".sessions-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// UniqueName returns base when free, else base-2, base-3, ...
func UniqueName(base string, taken []string) string {
	used := make(map[string]bool, len(taken))
	for _, n := range taken {
		used[n] = true
	}
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if !used[candidate] {
			return candidate
		}
	}
}

// newID returns a random UUID (version 4).
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type discardLogger struct{}

func (discardLogger) Info(string, ...any)  {}
func (discardLogger) Error(string, ...any) {}
