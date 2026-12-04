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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/dxinli/claude-multi-session/internal/config"
	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/shell"
	"github.com/dxinli/claude-multi-session/internal/tmux"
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
			_, _ = os.Stdout.WriteString("STUB ECHO " + string(buf[:n]))
		}
		if err != nil {
			return
		}
	}
}

type testEnv struct {
	srvURL string
	cookie string
	mgr    *session.Manager
	runner *tmux.Runner
	cfg    *config.Config
}

func newTestEnv(t *testing.T) *testEnv {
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

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{Token: "test-token", StateDir: stateDir, Port: 0}
	mgr, err := session.NewManager(session.Options{
		Runner:      runner,
		StateDir:    stateDir,
		Logger:      logger,
		PaneCommand: func(*session.Session) string { return stub },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mgr.Shutdown()
		_ = exec.Command("tmux", "-L", socket, "kill-server").Run()
	})

	webFS, err := fs.Sub(web.FS, ".")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(cfg, mgr, webFS, logger)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	return &testEnv{srvURL: ts.URL, cookie: login(t, ts.URL, cfg.Token), mgr: mgr, runner: runner, cfg: cfg}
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
