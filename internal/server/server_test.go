package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/dxinli/claude-multi-session/internal/config"
	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/shell"
	"github.com/dxinli/claude-multi-session/internal/terminal"
	"github.com/dxinli/claude-multi-session/internal/tmux"
	"github.com/dxinli/claude-multi-session/internal/transcript"
	"github.com/dxinli/claude-multi-session/web"
)

// TestMain doubles as the stub pane program: tmux runs this test binary with
// CMS_STUB_MAIN=1, which echoes every line instead of running claude.
func TestMain(m *testing.M) {
	if os.Getenv("CMS_STUB_MAIN") == "1" {
		runStub()
		return
	}
	os.Exit(m.Run())
}

func runStub() {
	_, _ = os.Stdout.WriteString("STUB READY\r\n")
	buf := make([]byte, 4096)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			// EXITNOW lets a test make the pane exit with code 0.
			if strings.Contains(string(buf[:n]), "EXITNOW") {
				_, _ = os.Stdout.WriteString("STUB BYE\r\n")
				return
			}
			_, _ = os.Stdout.WriteString("STUB ECHO " + string(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}

type testEnv struct {
	srvURL      string
	cookie      string
	mgr         *session.Manager
	termMgr     *terminal.Manager
	runner      *tmux.Runner
	cfg         *config.Config
	projectsDir string
	srv         *Server
	// stop shuts down the HTTP test server, to simulate a service restart.
	stop func()
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	return newTestEnvWithClaudePath(t, "")
}

// newTestEnvWithClaudePath is newTestEnv with a configured claude executable,
// for tests that drive /api/claude against a fake claude.
func newTestEnvWithClaudePath(t *testing.T, claudePath string) *testEnv {
	return newTestEnvAt(t, claudePath, nil)
}

// newTestEnvAt is newTestEnv with a custom pane command; nil keeps the echo stub.
// A test that wants the pane to exit on its own uses a different command.
func newTestEnvAt(t *testing.T, claudePath string, pane func(*session.Session) string) *testEnv {
	t.Helper()
	return newTestEnvWithPane(t, claudePath, pane, true)
}

// newTestEnvDefaultPane keeps the production pane-command builder and only
// substitutes the claude executable, so a test can observe the exact argv the
// pane receives (including --resume <id>).
func newTestEnvDefaultPane(t *testing.T, claudePath string) *testEnv {
	t.Helper()
	return newTestEnvWithPane(t, claudePath, nil, false)
}

func newTestEnvWithPane(t *testing.T, claudePath string, pane func(*session.Session) string, usePane bool) *testEnv {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux 不可用，跳过 HTTP/WS 边界测试")
	}

	dir := t.TempDir()
	stateDir := filepath.Join(dir, "state")
	confPath := filepath.Join(dir, "tmux.conf")
	if err := os.WriteFile(confPath, []byte(tmux.DefaultConfigFile), 0o600); err != nil {
		t.Fatal(err)
	}
	socket := fmt.Sprintf("cms_test_%d_%d", os.Getpid(), time.Now().UnixNano())
	runner := &tmux.Runner{SocketName: socket, ConfigPath: confPath}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stub := "exec env CMS_STUB_MAIN=1 " + shell.Quote(exe)
	if usePane && pane == nil {
		pane = func(*session.Session) string { return stub }
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	projectsDir := filepath.Join(dir, "projects")
	cfg := &config.Config{
		Token:       "test-token",
		StateDir:    stateDir,
		ProjectsDir: projectsDir,
		Port:        0,
		ClaudePath:  claudePath,
	}
	opts := session.Options{
		Runner:      runner,
		StateDir:    stateDir,
		ProjectsDir: projectsDir,
		Logger:      logger,
	}
	if usePane {
		opts.PaneCommand = pane
	} else {
		// Production pane command builder; ClaudePath is the stub executable.
		opts.ClaudePath = claudePath
	}
	mgr, err := session.NewManager(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mgr.Shutdown()
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})

	termMgr, err := terminal.NewManager(terminal.Options{
		Runner:   runner,
		StateDir: stateDir,
		Logger:   logger,
		// Keep tests off the user's login shell; tests that need a real shell
		// configure their own manager.
		ShellCommand: func(string) string { return "exec sleep 30" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { termMgr.Shutdown() })

	webFS, err := fs.Sub(web.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(cfg, mgr, webFS, logger, termMgr)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	// Hook settings need the real listener address; the httptest port is only
	// known after it starts.
	mgr.SetHookBaseURL(ts.URL)

	return &testEnv{
		srvURL:      ts.URL,
		cookie:      login(t, ts.URL, cfg.Token),
		mgr:         mgr,
		termMgr:     termMgr,
		runner:      runner,
		cfg:         cfg,
		projectsDir: projectsDir,
		srv:         srv,
		stop:        ts.Close,
	}
}

func login(t *testing.T, baseURL, token string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"token": token})
	resp, err := http.Post(baseURL+"/api/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("login status = %d, want 204", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == cookieName {
			return c.Name + "=" + c.Value
		}
	}
	t.Fatal("login did not set the token cookie")
	return ""
}

func (e *testEnv) req(t *testing.T, method, path, body string) (*http.Response, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, e.srvURL+path, rdr)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", e.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func (e *testEnv) dial(t *testing.T, sessionID string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	wsURL := "ws" + strings.TrimPrefix(e.srvURL, "http") + "/api/ws?session=" + sessionID
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": []string{e.cookie}},
	})
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func readFrame(t *testing.T, conn *websocket.Conn) serverMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read ws: %v", err)
	}
	var msg serverMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("bad frame %q: %v", data, err)
	}
	return msg
}

func readUntil(t *testing.T, conn *websocket.Conn, want string) string {
	t.Helper()
	var seen strings.Builder
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		msg := readFrame(t, conn)
		if msg.Type != "output" && msg.Type != "scrollback" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(msg.Data)
		if err != nil {
			t.Fatalf("bad base64: %v", err)
		}
		seen.Write(raw)
		if strings.Contains(seen.String(), want) {
			return seen.String()
		}
	}
	t.Fatalf("没有收到包含 %q 的输出；已收到 %q", want, seen.String())
	return ""
}

func TestLoginAndSessionLifecycle(t *testing.T) {
	env := newTestEnv(t)

	// Unauthenticated access is rejected.
	resp, _ := http.Get(env.srvURL + "/api/sessions")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	// Wrong token is rejected.
	bad, _ := json.Marshal(map[string]string{"token": "wrong"})
	resp, err := http.Post(env.srvURL+"/api/login", "application/json", bytes.NewReader(bad))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad login = %d, want 401", resp.StatusCode)
	}

	// Invalid cwd is rejected.
	resp, data := env.req(t, http.MethodPost, "/api/sessions", `{"name":"x","cwd":"/no/such/dir"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("create with bad cwd = %d (%s), want 400", resp.StatusCode, data)
	}

	// Create a Session.
	cwd := t.TempDir()
	body, _ := json.Marshal(map[string]string{"name": "tracer", "cwd": cwd})
	resp, data = env.req(t, http.MethodPost, "/api/sessions", string(body))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d (%s), want 201", resp.StatusCode, data)
	}
	var created session.Info
	if err := json.Unmarshal(data, &created); err != nil {
		t.Fatal(err)
	}
	if created.Name != "tracer" || created.Cwd != cwd {
		t.Fatalf("created = %+v", created)
	}
	if created.State != session.StateRunning {
		t.Fatalf("state = %q, want running", created.State)
	}
	if created.Cols != 120 || created.Rows != 36 {
		t.Fatalf("size = %dx%d, want 120x36", created.Cols, created.Rows)
	}

	// The list shows it.
	resp, data = env.req(t, http.MethodGet, "/api/sessions", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d", resp.StatusCode)
	}
	var list []session.Info
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("list = %+v", list)
	}

	// Attach over WebSocket, type, and see the stub answer.
	conn := env.dial(t, created.ID)
	input := base64.StdEncoding.EncodeToString([]byte("hello\r"))
	if err := conn.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"input","data":"`+input+`"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn, "STUB ECHO hello")

	// While attached the state is "attached".
	resp, data = env.req(t, http.MethodGet, "/api/sessions", "")
	resp.Body.Close()
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if list[0].State != session.StateAttached {
		t.Fatalf("state while attached = %q, want attached", list[0].State)
	}

	// Resize reaches the pane.
	if err := conn.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatal(err)
	}
	waitForPaneSize(t, env, created.ID, 100, 30)

	// Close the browser side; the Session survives.
	conn.CloseNow()
	waitFor(t, 10*time.Second, func() bool {
		_, data := env.req(t, http.MethodGet, "/api/sessions", "")
		var now []session.Info
		if err := json.Unmarshal(data, &now); err != nil {
			return false
		}
		return len(now) == 1 && now[0].State == session.StateRunning
	})

	// Reattach: Replay contains the earlier output, then live output.
	conn2 := env.dial(t, created.ID)
	first := readFrame(t, conn2)
	if first.Type != "scrollback" {
		t.Fatalf("first frame after reattach = %q, want scrollback", first.Type)
	}
	raw, err := base64.StdEncoding.DecodeString(first.Data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "STUB ECHO hello") {
		t.Fatalf("Replay = %q, want the earlier echo", raw)
	}

	input2 := base64.StdEncoding.EncodeToString([]byte("again\r"))
	if err := conn2.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"input","data":"`+input2+`"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn2, "STUB ECHO again")
}

func TestPortInUseMessage(t *testing.T) {
	ln, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()

	_, err = Listen(addr)
	if err == nil {
		t.Fatal("second Listen succeeded, want EADDRINUSE")
	}
	var pue *PortInUseError
	if !errors.As(err, &pue) {
		t.Fatalf("error = %T, want *PortInUseError", err)
	}
	msg := err.Error()
	for _, want := range []string{"ss -ltnp", "Get-NetTCPConnection", "WSL", "自动递增"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
}

func waitForPaneSize(t *testing.T, env *testEnv, id string, cols, rows int) {
	t.Helper()
	waitFor(t, 10*time.Second, func() bool {
		out, err := exec.Command("tmux", "-L", env.runner.SocketName,
			"display-message", "-p", "-t", "cms_"+id, "#{window_width}x#{window_height}").Output()
		if err != nil {
			return false
		}
		return strings.TrimSpace(string(out)) == fmt.Sprintf("%dx%d", cols, rows)
	})
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("等待条件超时")
}

func decodeSession(t *testing.T, data []byte) session.Info {
	t.Helper()
	var info session.Info
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatalf("decode session %q: %v", data, err)
	}
	return info
}

func decodeList(t *testing.T, data []byte) []session.Info {
	t.Helper()
	var list []session.Info
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("decode list %q: %v", data, err)
	}
	return list
}

// TestSessionListCreateRenameClose walks the multi-Session surface: two
// Sessions exist at once, they are listed, one is renamed, one is closed, and
// the closed name is free again.
func TestSessionListCreateRenameClose(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	t.Cleanup(func() { env.mgr.Shutdown() })

	a, err := env.mgr.Create(ctx, "alpha", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := env.mgr.Create(ctx, "beta", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), b.Meta().ID) })

	resp, data := env.req(t, http.MethodGet, "/api/sessions", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d (%s)", resp.StatusCode, data)
	}
	list := decodeList(t, data)
	if len(list) != 2 {
		t.Fatalf("list = %+v, want two Sessions", list)
	}

	// Rename alpha.
	resp, data = env.req(t, http.MethodPatch, "/api/sessions/"+a.Meta().ID, `{"name":"alpha-renamed"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("rename = %d (%s)", resp.StatusCode, data)
	}
	if got := decodeSession(t, data); got.Name != "alpha-renamed" {
		t.Fatalf("renamed = %q", got.Name)
	}

	// Renaming to a live name is rejected.
	resp, data = env.req(t, http.MethodPatch, "/api/sessions/"+a.Meta().ID, `{"name":"beta"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("rename to a live name = %d (%s), want 400", resp.StatusCode, data)
	}

	// A blank rename is rejected, and a missing Session is 404.
	resp, _ = env.req(t, http.MethodPatch, "/api/sessions/"+a.Meta().ID, `{"name":"  "}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("blank rename = %d, want 400", resp.StatusCode)
	}
	resp, _ = env.req(t, http.MethodPatch, "/api/sessions/missing", `{"name":"x"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("rename missing = %d, want 404", resp.StatusCode)
	}

	// Close beta, then the name is free again.
	resp, data = env.req(t, http.MethodDelete, "/api/sessions/"+b.Meta().ID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("close = %d (%s), want 204", resp.StatusCode, data)
	}
	_, data = env.req(t, http.MethodGet, "/api/sessions", "")
	for _, s := range decodeList(t, data) {
		if s.ID == b.Meta().ID {
			t.Fatalf("closed Session still listed: %+v", s)
		}
	}
	resp, data = env.req(t, http.MethodPost, "/api/sessions",
		`{"name":"beta","cwd":`+quoteJSON(t.TempDir())+`}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create with a freed name = %d (%s)", resp.StatusCode, data)
	}
	reused := decodeSession(t, data)
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), reused.ID) })
	if reused.Name != "beta" {
		t.Fatalf("reused name = %q, want beta", reused.Name)
	}

	resp, _ = env.req(t, http.MethodDelete, "/api/sessions/missing", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("close missing = %d, want 404", resp.StatusCode)
	}
}

// TestRecentlyClosedAPI covers the 最近关闭 surface: closing records the
// Session, reopening resumes it, and deleting forgets the record.
func TestRecentlyClosedAPI(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	t.Cleanup(func() { env.mgr.Shutdown() })
	s, err := env.mgr.Create(ctx, "closed-api", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := s.Meta()

	resp, data := env.req(t, http.MethodGet, "/api/closed", "")
	if resp.StatusCode != http.StatusOK || strings.TrimSpace(string(data)) != "[]" {
		t.Fatalf("closed list = %d %s, want empty", resp.StatusCode, data)
	}

	resp, data = env.req(t, http.MethodDelete, "/api/sessions/"+old.ID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("close = %d (%s)", resp.StatusCode, data)
	}
	resp, data = env.req(t, http.MethodGet, "/api/closed", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("closed list = %d (%s)", resp.StatusCode, data)
	}
	var closed []session.ClosedInfo
	if err := json.Unmarshal(data, &closed); err != nil {
		t.Fatalf("decode closed %q: %v", data, err)
	}
	if len(closed) != 1 || closed[0].ID != old.ID || closed[0].ClaudeSessionID != old.ClaudeSessionID {
		t.Fatalf("closed = %+v, want the closed Session", closed)
	}

	resp, data = env.req(t, http.MethodPost, "/api/closed/"+old.ID+"/reopen", "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("reopen = %d (%s)", resp.StatusCode, data)
	}
	reopened := decodeSession(t, data)
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), reopened.ID) })
	if reopened.ID == old.ID {
		t.Fatal("reopen reused the old Session ID")
	}
	if reopened.ClaudeSessionID != old.ClaudeSessionID {
		t.Fatalf("reopened Claude Session ID = %q, want %q", reopened.ClaudeSessionID, old.ClaudeSessionID)
	}

	// Close the reopened Session, then delete its record permanently.
	resp, _ = env.req(t, http.MethodDelete, "/api/sessions/"+reopened.ID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("close reopened = %d", resp.StatusCode)
	}
	resp, data = env.req(t, http.MethodDelete, "/api/closed/"+reopened.ID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete closed = %d (%s)", resp.StatusCode, data)
	}
	_, data = env.req(t, http.MethodGet, "/api/closed", "")
	if strings.TrimSpace(string(data)) != "[]" {
		t.Fatalf("closed after delete = %s, want empty", data)
	}
	resp, _ = env.req(t, http.MethodDelete, "/api/closed/"+reopened.ID, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("delete missing closed = %d, want 404", resp.StatusCode)
	}
}

// TestCreateSessionWithLaunchOptions checks that the modal's permission mode
// and model reach the real pane command, and that the info reports them.
func TestCreateSessionWithLaunchOptions(t *testing.T) {
	stubDir := t.TempDir()
	argvPath := filepath.Join(stubDir, "argv")
	stubPath := filepath.Join(stubDir, "stub-claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + shell.Quote(argvPath) + "\nsleep 30\n"
	if err := os.WriteFile(stubPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	env := newTestEnvDefaultPane(t, stubPath)
	cwd := t.TempDir()
	resp, data := env.req(t, http.MethodPost, "/api/sessions",
		`{"name":"with-options","cwd":`+quoteJSON(cwd)+
			`,"permissionMode":"acceptEdits","model":"sonnet"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d (%s)", resp.StatusCode, data)
	}
	info := decodeSession(t, data)
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), info.ID) })
	if info.PermissionMode != "acceptEdits" || info.Model != "sonnet" {
		t.Fatalf("created info = %+v, want acceptEdits/sonnet", info)
	}

	deadline := time.Now().Add(10 * time.Second)
	var argv string
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(argvPath)
		if err == nil && len(b) > 0 {
			argv = string(b)
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, want := range []string{"--permission-mode\nacceptEdits", "--model\nsonnet"} {
		if !strings.Contains(argv, want) {
			t.Fatalf("pane argv = %q, want %q", argv, want)
		}
	}

	resp, data = env.req(t, http.MethodPost, "/api/sessions",
		`{"cwd":`+quoteJSON(cwd)+`,"permissionMode":"yolo"}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid mode = %d (%s), want 400", resp.StatusCode, data)
	}
}

// TestFSListing covers the New Session folder browser: folders only, a parent
// for "..", roots when no path is given, and client errors for non-folders.
func TestFSListing(t *testing.T) {
	env := newTestEnv(t)
	root := t.TempDir()
	for _, name := range []string{"alpha", "beta", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	env.cfg.Roots = []string{root}

	resp, _ := http.Get(env.srvURL + "/api/fs?path=" + url.QueryEscape(root))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated fs = %d, want 401", resp.StatusCode)
	}

	resp, data := env.req(t, http.MethodGet, "/api/fs?path="+url.QueryEscape(root), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fs = %d (%s)", resp.StatusCode, data)
	}
	var listing fsResponse
	if err := json.Unmarshal(data, &listing); err != nil {
		t.Fatalf("decode fs %q: %v", data, err)
	}
	if listing.Path != root || listing.Parent != filepath.Dir(root) {
		t.Fatalf("fs path/parent = %q/%q, want %q/%q", listing.Path, listing.Parent, root, filepath.Dir(root))
	}
	names := map[string]bool{}
	for _, e := range listing.Entries {
		names[e.Name] = true
		if !e.IsDir {
			t.Fatalf("entry %+v is not a folder", e)
		}
	}
	for _, want := range []string{"alpha", "beta", ".hidden"} {
		if !names[want] {
			t.Fatalf("fs entries = %+v, missing %s", listing.Entries, want)
		}
	}
	if names["file.txt"] {
		t.Fatal("fs listed a file; only folders are selectable")
	}

	// No path lists the configured roots.
	resp, data = env.req(t, http.MethodGet, "/api/fs", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("roots fs = %d (%s)", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, &listing); err != nil {
		t.Fatal(err)
	}
	if len(listing.Entries) != 1 || listing.Entries[0].Path != root {
		t.Fatalf("root entries = %+v, want %q", listing.Entries, root)
	}

	for _, bad := range []string{
		"/api/fs?path=" + url.QueryEscape(filepath.Join(root, "file.txt")),
		"/api/fs?path=" + url.QueryEscape(filepath.Join(root, "missing")),
		"/api/fs?path=relative",
	} {
		resp, data = env.req(t, http.MethodGet, bad, "")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s = %d (%s), want 400", bad, resp.StatusCode, data)
		}
	}
}

func writeInput(t *testing.T, conn *websocket.Conn, text string) {
	t.Helper()
	input := base64.StdEncoding.EncodeToString([]byte(text))
	if err := conn.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"input","data":"`+input+`"}`)); err != nil {
		t.Fatal(err)
	}
}

// readExitFrame reads frames until the exit frame and returns its code.
func readExitFrame(t *testing.T, conn *websocket.Conn) int {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if msg := readFrame(t, conn); msg.Type == "exit" {
			return msg.ExitCode
		}
	}
	t.Fatal("没有收到 exit 帧")
	return 0
}

// TestSessionExitAndRestart drives the exit path and both restart modes through
// the HTTP/WS boundary: the stub exits, the list shows exited with the code,
// Replay keeps the last screen, a plain restart continues the conversation, and
// a restart that asks for a new conversation starts fresh. Restarting a running
// Session is a conflict.
func TestSessionExitAndRestart(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	sess, err := env.mgr.Create(ctx, "restarter", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	id := sess.Meta().ID
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), id) })

	// Make the stub exit; the attached browser receives the exit frame. The
	// first input proves the Attach path is live: the stub may have printed its
	// ready line before pipe-pane was installed, so the echo is what Replay holds.
	conn := env.dial(t, id)
	writeInput(t, conn, "hello\r")
	readUntil(t, conn, "STUB ECHO hello")
	writeInput(t, conn, "EXITNOW\r")
	if code := readExitFrame(t, conn); code != 0 {
		t.Fatalf("exit frame code = %d, want 0", code)
	}
	conn.CloseNow()

	// The list shows exited with the code, and Replay keeps the last screen.
	_, data := env.req(t, http.MethodGet, "/api/sessions", "")
	var exited session.Info
	for _, s := range decodeList(t, data) {
		if s.ID == id {
			exited = s
		}
	}
	if exited.State != session.StateExited {
		t.Fatalf("state after exit = %q, want exited", exited.State)
	}
	if exited.ExitCode == nil || *exited.ExitCode != 0 {
		t.Fatalf("exit code = %v, want 0", exited.ExitCode)
	}
	replayConn := env.dial(t, id)
	first := readFrame(t, replayConn)
	if first.Type != "scrollback" {
		t.Fatalf("first frame after exit = %q, want scrollback", first.Type)
	}
	raw, err := base64.StdEncoding.DecodeString(first.Data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "STUB BYE") {
		t.Fatalf("Replay after exit = %q, want the final screen", raw)
	}
	replayConn.CloseNow()

	// Restart without a body continues the conversation (resume defaults true).
	resp, data := env.req(t, http.MethodPost, "/api/sessions/"+id+"/restart", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restart = %d (%s), want 200", resp.StatusCode, data)
	}
	if got := decodeSession(t, data); got.State != session.StateRunning || got.ExitCode != nil {
		t.Fatalf("restarted Session = %+v, want running without an exit code", got)
	}
	// Replay is the new process's output only: the old conversation, whose final
	// screen ended with STUB BYE, is gone. An empty Replay sends no scrollback
	// frame, so input is what makes the new output arrive.
	resumed := env.dial(t, id)
	writeInput(t, resumed, "hello again\r")
	restartOutput := readUntil(t, resumed, "STUB ECHO hello again")
	if strings.Contains(restartOutput, "STUB BYE") {
		t.Fatalf("Replay after restart = %q, want it not to hold the old conversation", restartOutput)
	}

	// A running Session cannot be restarted again.
	resp, data = env.req(t, http.MethodPost, "/api/sessions/"+id+"/restart", `{"resume":true}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("restart of a running Session = %d (%s), want 409", resp.StatusCode, data)
	}
	resumed.CloseNow()

	// Exit again, then start a new conversation.
	conn2 := env.dial(t, id)
	writeInput(t, conn2, "ping\r")
	readUntil(t, conn2, "STUB ECHO ping")
	writeInput(t, conn2, "EXITNOW\r")
	readExitFrame(t, conn2)
	conn2.CloseNow()

	resp, data = env.req(t, http.MethodPost, "/api/sessions/"+id+"/restart", `{"resume":false}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restart with a new conversation = %d (%s), want 200", resp.StatusCode, data)
	}
	if got := decodeSession(t, data); got.State != session.StateRunning {
		t.Fatalf("new-conversation Session = %+v, want running", got)
	}
	fresh := env.dial(t, id)
	writeInput(t, fresh, "fresh\r")
	readUntil(t, fresh, "STUB ECHO fresh")
	fresh.CloseNow()

	resp, _ = env.req(t, http.MethodPost, "/api/sessions/missing/restart", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("restart missing = %d, want 404", resp.StatusCode)
	}
}

// TestSessionListSurvivesRestart checks that the list read after a fresh
// Manager over the same StateDir matches what was persisted before.
func TestSessionListSurvivesRestart(t *testing.T) {
	env := newTestEnv(t)
	add, err := env.mgr.Create(context.Background(), "keeper", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), add.Meta().ID) })
	_, beforeData := env.req(t, http.MethodGet, "/api/sessions", "")

	env.mgr.Shutdown()
	webFS, err := fs.Sub(web.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reloaded, err := session.NewManager(session.Options{
		Runner:      env.runner,
		StateDir:    env.cfg.StateDir,
		Logger:      logger,
		PaneCommand: func(*session.Session) string { return "true" },
	})
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := New(env.cfg, reloaded, webFS, logger)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(restarted.Handler())
	t.Cleanup(ts.Close)
	req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/sessions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Cookie", env.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	want := decodeList(t, beforeData)
	got := decodeList(t, after)
	if len(got) != len(want) {
		t.Fatalf("list after restart = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Name != want[i].Name || got[i].Cwd != want[i].Cwd {
			t.Fatalf("entry %d after restart = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRootsListsExistingDirectoriesOnly(t *testing.T) {
	env := newTestEnv(t)
	present := t.TempDir()
	missing := filepath.Join(t.TempDir(), "gone")
	env.cfg.Roots = []string{present, missing}

	resp, data := env.req(t, http.MethodGet, "/api/roots", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("roots = %d (%s)", resp.StatusCode, data)
	}
	var got rootsResponse
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Roots) != 1 || got.Roots[0] != present {
		t.Fatalf("roots = %+v, want only %s", got.Roots, present)
	}

	// Roots are not a sandbox: a directory outside them is still accepted.
	resp, data = env.req(t, http.MethodPost, "/api/sessions",
		`{"name":"outside","cwd":`+quoteJSON(t.TempDir())+`}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create outside roots = %d (%s), want 201", resp.StatusCode, data)
	}
	created := decodeSession(t, data)
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), created.ID) })
}

func quoteJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestClosedSessionAttachGetsExitFrame checks that an Attach on a Session that
// is closed while connected receives the exit frame.
func TestClosedSessionAttachGetsExitFrame(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "closing", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conn := env.dial(t, sess.Meta().ID)
	input := base64.StdEncoding.EncodeToString([]byte("hello\r"))
	if err := conn.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"input","data":"`+input+`"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn, "STUB ECHO hello")

	if err := env.mgr.Close(context.Background(), sess.Meta().ID); err != nil {
		t.Fatalf("close: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var msg serverMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		if msg.Type == "exit" {
			return
		}
	}
}

// writeFakeClaude writes an executable stand-in for the claude CLI. Tests pass
// its path as ClaudePath so no real claude runs.
func writeFakeClaude(t *testing.T, dir, script string) string {
	t.Helper()
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClaudeVersionEndpoint(t *testing.T) {
	fake := writeFakeClaude(t, t.TempDir(), `case "$1" in
--version) echo '9.9.9 (Claude Code)' ;;
*) echo "unexpected args: $*" >&2; exit 2 ;;
esac`)
	env := newTestEnvWithClaudePath(t, fake)

	// The endpoint is behind the token cookie like every other /api route.
	resp, _ := http.Get(env.srvURL + "/api/claude")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /api/claude = %d, want 401", resp.StatusCode)
	}

	resp, data := env.req(t, http.MethodGet, "/api/claude", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/claude = %d (%s), want 200", resp.StatusCode, data)
	}
	var info claudeInfoResponse
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatalf("decode %q: %v", data, err)
	}
	if info.Version != "9.9.9" {
		t.Fatalf("version = %q, want 9.9.9", info.Version)
	}
	if info.Path != fake {
		t.Fatalf("path = %q, want %q", info.Path, fake)
	}
	if info.Error != "" {
		t.Fatalf("unexpected error field: %q", info.Error)
	}
}

func TestClaudeVersionEndpointReportsFailureInBody(t *testing.T) {
	fake := writeFakeClaude(t, t.TempDir(), `echo 'claude: broken install'; exit 2`)
	env := newTestEnvWithClaudePath(t, fake)

	resp, data := env.req(t, http.MethodGet, "/api/claude", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/claude = %d (%s), want 200 with an error field", resp.StatusCode, data)
	}
	var info claudeInfoResponse
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatalf("decode %q: %v", data, err)
	}
	if info.Version != "" || info.Error == "" {
		t.Fatalf("info = %+v, want an empty version and a reported error", info)
	}
	if !strings.Contains(info.Error, "broken install") {
		t.Fatalf("error = %q, want the CLI output", info.Error)
	}
}

func TestClaudeUpdateEndpoint(t *testing.T) {
	fake := writeFakeClaude(t, t.TempDir(), `case "$1" in
--version) echo '9.9.9 (Claude Code)' ;;
update) printf 'Checking for updates...\nSuccessfully updated to 9.9.9\n' ;;
*) echo "unexpected args: $*" >&2; exit 2 ;;
esac`)
	env := newTestEnvWithClaudePath(t, fake)

	resp, data := env.req(t, http.MethodPost, "/api/claude/update", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/claude/update = %d (%s), want 200", resp.StatusCode, data)
	}
	var upd claudeUpdateResponse
	if err := json.Unmarshal(data, &upd); err != nil {
		t.Fatalf("decode %q: %v", data, err)
	}
	if !strings.Contains(upd.Output, "Successfully updated to 9.9.9") {
		t.Fatalf("output = %q, want the CLI's update output", upd.Output)
	}
	if upd.Version != "9.9.9" {
		t.Fatalf("version = %q, want the version after update", upd.Version)
	}
	if upd.Error != "" {
		t.Fatalf("unexpected error field: %q", upd.Error)
	}
}

func TestClaudeUpdateEndpointFailureReturnsOutputAndError(t *testing.T) {
	fake := writeFakeClaude(t, t.TempDir(), `echo 'update failed: network unreachable'; exit 4`)
	env := newTestEnvWithClaudePath(t, fake)

	resp, data := env.req(t, http.MethodPost, "/api/claude/update", "")
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("failed update = %d (%s), want 500", resp.StatusCode, data)
	}
	var upd claudeUpdateResponse
	if err := json.Unmarshal(data, &upd); err != nil {
		t.Fatalf("decode %q: %v", data, err)
	}
	if !strings.Contains(upd.Output, "update failed: network unreachable") {
		t.Fatalf("output = %q, want the CLI's output on failure", upd.Output)
	}
	if upd.Error == "" {
		t.Fatal("error is empty; the page needs it to stop spinning and explain the failure")
	}
}

// recycleService closes the test HTTP server and its Manager the way a service
// stop does, leaving the tmux sessions running, then opens a new Manager over
// the same StateDir and tmux socket, reconciles it, and serves it on a new
// address. The returned env is the restarted service.
func (e *testEnv) recycleService(t *testing.T) *testEnv {
	t.Helper()
	e.mgr.Shutdown()
	if e.stop != nil {
		e.stop()
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr, err := session.NewManager(session.Options{
		Runner:      e.runner,
		StateDir:    e.cfg.StateDir,
		ProjectsDir: e.cfg.ProjectsDir,
		Logger:      logger,
		PaneCommand: func(*session.Session) string { return "true" },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Reconcile(context.Background()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	webFS, err := fs.Sub(web.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(e.cfg, mgr, webFS, logger)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	mgr.SetHookBaseURL(ts.URL)
	return &testEnv{
		srvURL:      ts.URL,
		cookie:      e.cookie,
		mgr:         mgr,
		runner:      e.runner,
		cfg:         e.cfg,
		projectsDir: e.projectsDir,
		srv:         srv,
		stop:        ts.Close,
	}
}

// TestServiceRestartReconnectsAndReplays checks the service restart path at the
// HTTP/WebSocket boundary: a Session that was running when the service stopped
// is listed again as running, its Attach gets the pane screen as Replay, and it
// keeps accepting input.
func TestServiceRestartReconnectsAndReplays(t *testing.T) {
	env := newTestEnv(t)
	created, err := env.mgr.Create(context.Background(), "survivor", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	conn := env.dial(t, created.Meta().ID)
	input := base64.StdEncoding.EncodeToString([]byte("before restart\r"))
	if err := conn.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"input","data":"`+input+`"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn, "STUB ECHO before restart")

	restarted := env.recycleService(t)
	_, data := restarted.req(t, http.MethodGet, "/api/sessions", "")
	list := decodeList(t, data)
	if len(list) != 1 {
		t.Fatalf("list after restart = %+v, want one Session", list)
	}
	got := list[0]
	if got.ID != created.Meta().ID || got.State != session.StateRunning {
		t.Fatalf("Session after restart = %+v, want the same ID in running", got)
	}
	if got.ExitCode != nil {
		t.Fatalf("reconnected Session reports exit code %v", *got.ExitCode)
	}

	conn2 := restarted.dial(t, got.ID)
	replay := ""
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(replay, "STUB ECHO before restart") {
		msg := readFrame(t, conn2)
		if msg.Type != "scrollback" && msg.Type != "output" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(msg.Data)
		if err != nil {
			t.Fatal(err)
		}
		replay += string(raw)
	}
	if !strings.Contains(replay, "STUB ECHO before restart") {
		t.Fatalf("Replay after restart = %q, want the pane screen", replay)
	}

	input2 := base64.StdEncoding.EncodeToString([]byte("after restart\r"))
	if err := conn2.Write(context.Background(), websocket.MessageText,
		[]byte(`{"type":"input","data":"`+input2+`"}`)); err != nil {
		t.Fatal(err)
	}
	readUntil(t, conn2, "STUB ECHO after restart")
}

// TestServiceRestartAdoptsOrphan checks that a cms_* tmux session without
// metadata shows up in the list after a restart, named after its directory, and
// can be attached.
func TestServiceRestartAdoptsOrphan(t *testing.T) {
	env := newTestEnv(t)
	adoptedCwd := t.TempDir()
	orphan := "cms_" + "11111111-2222-4333-8444-555555555555"
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := env.runner.NewSession(context.Background(), orphan, adoptedCwd,
		"exec env CMS_STUB_MAIN=1 "+shell.Quote(exe), 100, 30); err != nil {
		t.Fatal(err)
	}

	restarted := env.recycleService(t)
	_, data := restarted.req(t, http.MethodGet, "/api/sessions", "")
	list := decodeList(t, data)
	if len(list) != 1 {
		t.Fatalf("list after restart = %+v, want the adopted orphan only", list)
	}
	info := list[0]
	if info.Cwd != adoptedCwd {
		t.Fatalf("adopted cwd = %q, want %q", info.Cwd, adoptedCwd)
	}
	if want := filepath.Base(adoptedCwd); info.Name != want {
		t.Fatalf("adopted name = %q, want %q", info.Name, want)
	}
	if info.State != session.StateRunning {
		t.Fatalf("adopted state = %q, want running", info.State)
	}
	if !info.Adopted {
		t.Fatal("adopted Session is not flagged; the page would offer resume")
	}

	conn := restarted.dial(t, info.ID)
	readUntil(t, conn, "STUB READY")
}

// installTranscriptFixture copies a transcript fixture into the project
// directory a Session would use, so the timeline API reads it exactly as it
// would read a real Claude Code transcript.
func installTranscriptFixture(t *testing.T, env *testEnv, sess *session.Session, name string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "transcript", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(env.projectsDir, transcript.EncodeProjectDir(sess.Meta().Cwd))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, sess.Meta().ClaudeSessionID+".jsonl")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestTimelineEndpoint drives the read-only Timeline at the HTTP boundary:
// a managed Session's transcript renders into paired, render-ready items, the
// page is paginated by byte offset, and unknown Sessions are 404.
func TestTimelineEndpoint(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "timeline", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })
	installTranscriptFixture(t, env, sess, "normal.jsonl")
	id := sess.Meta().ID

	// Unauthenticated is rejected.
	resp, _ := http.Get(env.srvURL + "/api/sessions/" + id + "/timeline")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated timeline = %d, want 401", resp.StatusCode)
	}

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d (%s), want 200", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatalf("decode timeline %q: %v", data, err)
	}
	if tl.Unavailable {
		t.Fatalf("timeline unavailable: %s", tl.Reason)
	}
	if tl.SessionID != sess.Meta().ClaudeSessionID {
		t.Fatalf("sessionId = %q, want the Session's Claude Session ID", tl.SessionID)
	}
	if len(tl.Items) != 11 {
		t.Fatalf("got %d items, want 11: %+v", len(tl.Items), tl.Items)
	}
	if tl.Items[3].Kind != "tool" || tl.Items[3].Name != "Bash" || tl.Items[3].Status != "ok" {
		t.Fatalf("Bash item = %+v", tl.Items[3])
	}

	// A page asks for three items; before cursors backwards without overlap.
	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/timeline?limit=3", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("paged timeline = %d (%s)", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if len(tl.Items) != 3 || !tl.HasMore || tl.Before <= 0 {
		t.Fatalf("first page = %d items, hasMore=%v, before=%d", len(tl.Items), tl.HasMore, tl.Before)
	}
	firstPageFirstOffset := tl.Items[0].Offset
	resp, data = env.req(t, http.MethodGet,
		"/api/sessions/"+id+"/timeline?limit=3&before="+strconv.FormatInt(tl.Before, 10), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("older timeline = %d (%s)", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if len(tl.Items) != 3 {
		t.Fatalf("older page = %d items", len(tl.Items))
	}
	if tl.Items[0].Offset >= firstPageFirstOffset {
		t.Fatalf("older page offset %d >= first page %d", tl.Items[0].Offset, firstPageFirstOffset)
	}

	// Bad cursors and limits are client errors.
	for _, q := range []string{"?limit=abc", "?limit=0", "?before=-1", "?before=x"} {
		resp, _ = env.req(t, http.MethodGet, "/api/sessions/"+id+"/timeline"+q, "")
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("timeline%s = %d, want 400", q, resp.StatusCode)
		}
	}

	resp, _ = env.req(t, http.MethodGet, "/api/sessions/missing/timeline", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("timeline of a missing Session = %d, want 404", resp.StatusCode)
	}
}

// TestTimelineMissingTranscriptIs200 checks the degradation rule: no
// transcript is a normal state, not a server error.
func TestTimelineMissingTranscriptIs200(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "no-transcript", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline without a transcript = %d (%s), want 200", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if tl.Unavailable || !tl.Pending || tl.Reason == "" {
		t.Fatalf("timeline = %+v, want pending with a friendly reason", tl)
	}
	if len(tl.Items) != 0 {
		t.Fatalf("items = %+v, want none", tl.Items)
	}
}

// TestPromptInputEndpointWritesToAttachPTY checks the Prompt Box's HTTP input:
// base64 bytes reach the Attach PTY and the stub pane echoes them. Bad input
// is rejected before it reaches the PTY.
func TestPromptInputEndpointWritesToAttachPTY(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "prompt", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })
	id := sess.Meta().ID

	conn := env.dial(t, id)
	payload := base64.StdEncoding.EncodeToString([]byte("hello\r"))
	resp, data := env.req(t, http.MethodPost, "/api/sessions/"+id+"/input", `{"data":"`+payload+`"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("input = %d (%s), want 204", resp.StatusCode, data)
	}
	readUntil(t, conn, "STUB ECHO hello")

	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"invalid base64", `{"data":"!!!"}`, http.StatusBadRequest},
		{"empty", `{"data":""}`, http.StatusBadRequest},
		{"malformed", `{"data":`, http.StatusBadRequest},
		{"too large", `{"data":"` + base64.StdEncoding.EncodeToString(make([]byte, maxInputBytes+1)) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		resp, data = env.req(t, http.MethodPost, "/api/sessions/"+id+"/input", tc.body)
		if resp.StatusCode != tc.want {
			t.Errorf("%s = %d (%s), want %d", tc.name, resp.StatusCode, data, tc.want)
		}
	}

	resp, _ = env.req(t, http.MethodPost, "/api/sessions/missing/input", `{"data":"`+payload+`"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("input to a missing Session = %d, want 404", resp.StatusCode)
	}
}
