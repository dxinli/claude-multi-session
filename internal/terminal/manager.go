package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/dxinli/claude-multi-session/internal/shell"
	"github.com/dxinli/claude-multi-session/internal/tmux"
)

// Logger is the small logging surface used by the manager.
type Logger interface {
	Info(msg string, args ...any)
	Error(msg string, args ...any)
}

// Options configure a Terminal manager. Tests supply ShellCommand instead of a
// real login shell.
type Options struct {
	Runner   *tmux.Runner
	StateDir string
	Logger   Logger
	// Shell is the login shell path. Empty uses $SHELL, then /bin/bash.
	Shell string
	// ShellCommand overrides the pane command entirely (tests).
	ShellCommand func(cwd string) string
	Cols         int
	Rows         int
	RingSize     int
}

// Manager owns Terminals, their metadata and tmux sessions.
type Manager struct {
	mu        sync.Mutex
	opts      Options
	terminals map[string]*Terminal
	metaPath  string
	// closing marks Terminals whose Close is in progress, so a concurrent Close
	// fails fast instead of killing a half-removed tmux session.
	closing map[string]bool
}

// NewManager creates the state directory and restores metadata. Call Reconcile
// to reconnect Terminals whose tmux sessions survived a service restart.
func NewManager(opts Options) (*Manager, error) {
	if opts.Runner == nil {
		opts.Runner = &tmux.Runner{}
	}
	if opts.Logger == nil {
		opts.Logger = discardLogger{}
	}
	if opts.Cols <= 0 {
		opts.Cols = defaultCols
	}
	if opts.Rows <= 0 {
		opts.Rows = defaultRows
	}
	if opts.RingSize <= 0 {
		opts.RingSize = defaultRing
	}
	if opts.StateDir == "" {
		return nil, errors.New("缺少状态目录")
	}
	if err := os.MkdirAll(filepath.Join(opts.StateDir, "term-pipes"), 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		opts:      opts,
		terminals: make(map[string]*Terminal),
		metaPath:  filepath.Join(opts.StateDir, "terminals.json"),
		closing:   make(map[string]bool),
	}
	m.load()
	return m, nil
}

// List returns all Terminals oldest first.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.terminals))
	for _, t := range m.terminals {
		out = append(out, t.infoLocked())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// Get returns the Terminal with the given ID.
func (m *Manager) Get(id string) (*Terminal, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.terminals[id]
	return t, ok
}

// Create starts a detached tmux session running the login shell in cwd.
func (m *Manager) Create(ctx context.Context, name, cwd string) (*Terminal, error) {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return nil, errors.New("必须指定工作目录")
	}
	st, err := os.Stat(cwd)
	if err != nil {
		return nil, fmt.Errorf("工作目录不可访问: %s", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("工作目录不是目录: %s", cwd)
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, err
	}

	m.mu.Lock()
	base := strings.TrimSpace(name)
	if base == "" {
		base = filepath.Base(abs)
	}
	meta := Meta{
		ID:        newID(),
		Name:      uniqueNameLocked(base, m.terminals),
		Cwd:       abs,
		CreatedAt: time.Now(),
		Cols:      m.opts.Cols,
		Rows:      m.opts.Rows,
	}
	t := newTerminal(m, meta)
	m.terminals[meta.ID] = t
	m.persistLocked()
	m.mu.Unlock()

	if err := m.start(ctx, t); err != nil {
		m.mu.Lock()
		delete(m.terminals, meta.ID)
		m.persistLocked()
		m.mu.Unlock()
		return nil, err
	}
	return t, nil
}

// Reconcile reconnects Terminals whose tmux sessions survived a restart and
// marks the rest exited.
func (m *Manager) Reconcile(ctx context.Context) error {
	m.mu.Lock()
	list := make([]*Terminal, 0, len(m.terminals))
	for _, t := range m.terminals {
		list = append(list, t)
	}
	m.mu.Unlock()

	var firstErr error
	for _, t := range list {
		if m.opts.Runner.HasSession(ctx, t.TmuxName()) {
			if err := m.attachExisting(ctx, t); err != nil {
				m.opts.Logger.Error("恢复终端失败", "id", t.meta.ID, "err", err)
				m.markExited(t, -1)
				if firstErr == nil {
					firstErr = err
				}
			}
			continue
		}
		m.markExited(t, -1)
	}
	m.persist()
	return firstErr
}

// Close kills the tmux session, detaches the Attach PTY and forgets the
// Terminal.
func (m *Manager) Close(ctx context.Context, id string) error {
	m.mu.Lock()
	t, ok := m.terminals[id]
	if !ok || m.closing[id] {
		m.mu.Unlock()
		return ErrNotFound
	}
	m.closing[id] = true
	m.mu.Unlock()

	t.close(ctx)

	m.mu.Lock()
	delete(m.terminals, id)
	delete(m.closing, id)
	m.persistLocked()
	m.mu.Unlock()
	return nil
}

// Shutdown detaches every Terminal but leaves its tmux session running. It
// also stops the monitors: a service that is going away must not reattach.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	list := make([]*Terminal, 0, len(m.terminals))
	for _, t := range m.terminals {
		t.monitorStop = true
		list = append(list, t)
	}
	m.mu.Unlock()
	for _, t := range list {
		t.detach()
	}
}

func (m *Manager) start(ctx context.Context, t *Terminal) error {
	if err := m.opts.Runner.NewSession(ctx, t.TmuxName(), t.meta.Cwd, m.shellCommand(t.meta.Cwd), t.meta.Cols, t.meta.Rows); err != nil {
		return err
	}
	if err := m.attachExisting(ctx, t); err != nil {
		killCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = m.opts.Runner.KillSession(killCtx, t.TmuxName())
		cancel()
		return err
	}
	return nil
}

func (m *Manager) attachExisting(ctx context.Context, t *Terminal) error {
	if err := m.opts.Runner.SetSessionOptions(ctx, t.TmuxName()); err != nil {
		return err
	}
	if err := m.openCapturePipe(t); err != nil {
		return err
	}
	if err := m.opts.Runner.PipePane(ctx, t.TmuxName(), "exec cat > "+shell.Quote(t.pipe)); err != nil {
		return err
	}
	if err := m.startAttach(t); err != nil {
		return err
	}
	m.mu.Lock()
	t.exited = false
	t.monitorStop = false
	m.mu.Unlock()
	go t.readLoop()
	go t.drainLoop()
	go t.monitor()
	return nil
}

func (m *Manager) openCapturePipe(t *Terminal) error {
	pipePath := filepath.Join(m.opts.StateDir, "term-pipes", t.meta.ID+".fifo")
	if err := os.MkdirAll(filepath.Dir(pipePath), 0o700); err != nil {
		return err
	}
	_ = os.Remove(pipePath)
	if err := syscall.Mkfifo(pipePath, 0o600); err != nil {
		return fmt.Errorf("创建终端 FIFO 失败: %w", err)
	}
	fd, err := syscall.Open(pipePath, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("打开终端 FIFO 失败: %w", err)
	}
	if err := syscall.SetNonblock(fd, false); err != nil {
		syscall.Close(fd)
		return fmt.Errorf("设置终端 FIFO 阻塞模式失败: %w", err)
	}
	t.pipe = pipePath
	t.pipeFile = os.NewFile(uintptr(fd), pipePath)
	return nil
}

func (m *Manager) startAttach(t *Terminal) error {
	argv := m.opts.Runner.AttachCommand(t.TmuxName())
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = tmux.Environ()
	pt, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(t.meta.Cols), Rows: uint16(t.meta.Rows)})
	if err != nil {
		return fmt.Errorf("启动终端 Attach PTY 失败: %w", err)
	}
	done := make(chan struct{})
	m.mu.Lock()
	t.ptyFile = pt
	t.attachCmd = cmd
	t.attachDone = done
	t.closed = false
	m.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	return nil
}

func (m *Manager) reconnect(t *Terminal) error {
	m.mu.Lock()
	t.closed = false
	m.mu.Unlock()
	if err := m.startAttach(t); err != nil {
		return err
	}
	go t.drainLoop()
	return nil
}

func (m *Manager) shellCommand(cwd string) string {
	if m.opts.ShellCommand != nil {
		return m.opts.ShellCommand(cwd)
	}
	sh := m.opts.Shell
	if sh == "" {
		sh = os.Getenv("SHELL")
	}
	if sh == "" {
		if st, err := os.Stat("/bin/bash"); err == nil && !st.IsDir() {
			sh = "/bin/bash"
		} else {
			sh = "/bin/sh"
		}
	}
	return shell.Quote(sh) + " -l"
}

func (m *Manager) persist() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.persistLocked()
}

func (m *Manager) persistLocked() {
	metas := make([]Meta, 0, len(m.terminals))
	for _, t := range m.terminals {
		metas = append(metas, t.meta)
	}
	sort.Slice(metas, func(i, j int) bool { return metas[i].CreatedAt.Before(metas[j].CreatedAt) })
	if err := writeJSONAtomic(m.metaPath, metas); err != nil {
		m.opts.Logger.Error("写 terminals.json 失败", "err", err)
	}
}

func (m *Manager) load() {
	data, err := os.ReadFile(m.metaPath)
	if err != nil {
		return
	}
	var metas []Meta
	if err := json.Unmarshal(data, &metas); err != nil {
		m.opts.Logger.Error("解析 terminals.json 失败", "err", err)
		return
	}
	for _, meta := range metas {
		if meta.ID == "" {
			continue
		}
		if meta.Cols <= 0 {
			meta.Cols = m.opts.Cols
		}
		if meta.Rows <= 0 {
			meta.Rows = m.opts.Rows
		}
		t := newTerminal(m, meta)
		// Until Reconcile, the UI should not claim the shell is alive.
		t.exited = true
		m.terminals[meta.ID] = t
	}
}

func (m *Manager) markExited(t *Terminal, code int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.exited {
		return
	}
	t.exited = true
	t.meta.ExitCode = &code
	t.meta.ExitedAt = time.Now()
	t.closeDoneLocked()
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	s := hex.EncodeToString(b[:])
	return s[0:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:32]
}

func uniqueNameLocked(base string, terminals map[string]*Terminal) string {
	taken := make(map[string]bool, len(terminals))
	for _, t := range terminals {
		taken[t.meta.Name] = true
	}
	if !taken[base] {
		return base
	}
	for i := 2; ; i++ {
		name := fmt.Sprintf("%s-%d", base, i)
		if !taken[name] {
			return name
		}
	}
}

func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".terminals-*.json")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

type discardLogger struct{}

func (discardLogger) Info(string, ...any)  {}
func (discardLogger) Error(string, ...any) {}

// infoLocked is Info for callers that already hold m.mu.
func (t *Terminal) infoLocked() Info {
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
