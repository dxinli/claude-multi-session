package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func createTerminal(t *testing.T, env *testEnv, name, cwd string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name, "cwd": cwd})
	resp, data := env.req(t, http.MethodPost, "/api/terminals", string(body))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create terminal = %d: %s", resp.StatusCode, data)
	}
	var term map[string]any
	if err := json.Unmarshal(data, &term); err != nil {
		t.Fatal(err)
	}
	return term
}

func TestTerminalsAPI(t *testing.T) {
	env := newTestEnv(t)
	cwd := t.TempDir()
	term := createTerminal(t, env, "shell", cwd)
	id, _ := term["id"].(string)
	if id == "" {
		t.Fatalf("terminal = %+v, want an id", term)
	}
	if term["state"] != "running" {
		t.Fatalf("state = %v, want running", term["state"])
	}
	if !env.runner.HasSession(context.Background(), "cmst_"+id) {
		t.Fatal("terminal tmux session was not created")
	}

	resp, data := env.req(t, http.MethodGet, "/api/terminals", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list terminals = %d: %s", resp.StatusCode, data)
	}
	var list []map[string]any
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["id"] != id {
		t.Fatalf("list = %+v", list)
	}

	// The shell stub does not read input, but WriteInput must reach its PTY.
	input, _ := json.Marshal(map[string]string{
		"data": base64.StdEncoding.EncodeToString([]byte("echo hello\r")),
	})
	resp, data = env.req(t, http.MethodPost, "/api/terminals/"+id+"/input", string(input))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("terminal input = %d: %s", resp.StatusCode, data)
	}

	resp, _ = env.req(t, http.MethodDelete, "/api/terminals/"+id, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete terminal = %d", resp.StatusCode)
	}
	if env.runner.HasSession(context.Background(), "cmst_"+id) {
		t.Fatal("terminal tmux session survived delete")
	}
	resp, _ = env.req(t, http.MethodDelete, "/api/terminals/"+id, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("second delete = %d, want 404", resp.StatusCode)
	}
}

func TestTerminalNameDedupAndDefaultCwd(t *testing.T) {
	env := newTestEnv(t)
	root := t.TempDir()
	env.cfg.Roots = []string{root}

	first := createTerminal(t, env, "shell", "")
	if first["cwd"] != root {
		t.Fatalf("default cwd = %v, want %s", first["cwd"], root)
	}
	second := createTerminal(t, env, "shell", root)
	if second["name"] != "shell-2" {
		t.Fatalf("second name = %v, want shell-2", second["name"])
	}
}

func TestTerminalRequiresAuth(t *testing.T) {
	env := newTestEnv(t)
	resp, err := http.Get(env.srvURL + "/api/terminals")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", resp.StatusCode)
	}
}

func TestTerminalWebSocketAcceptsFrames(t *testing.T) {
	env := newTestEnv(t)
	term := createTerminal(t, env, "ws", t.TempDir())
	id := term["id"].(string)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(env.srvURL, "http") + "/api/terminals/" + id + "/ws"
	conn, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Cookie": []string{env.cookie}},
	})
	if err != nil {
		t.Fatalf("dial terminal ws: %v", err)
	}
	defer conn.CloseNow()

	resize, _ := json.Marshal(map[string]any{"type": "resize", "cols": 100, "rows": 30})
	if err := conn.Write(ctx, websocket.MessageText, resize); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	input, _ := json.Marshal(map[string]any{
		"type": "input",
		"data": base64.StdEncoding.EncodeToString([]byte("hi")),
	})
	if err := conn.Write(ctx, websocket.MessageText, input); err != nil {
		t.Fatalf("write input: %v", err)
	}
	// A successful write means the server accepted both frame types. The shell
	// stub may or may not echo output; the output path is covered by the
	// terminal package's TestInputOutput.
}
