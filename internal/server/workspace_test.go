package server

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	cmsgit "github.com/dxinli/claude-multi-session/internal/git"
	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

func gitRepoForTest(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", "-b", "main")
	writeTestFile(t, dir, "README.md", "one\n")
	run("add", "-A")
	run("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "initial")
	return dir
}

func writeTestFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func createWorkspaceSession(t *testing.T, env *testEnv, cwd, name string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"name": name, "cwd": cwd})
	resp, data := env.req(t, http.MethodPost, "/api/sessions", string(body))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create session = %d: %s", resp.StatusCode, data)
	}
	var info session.Info
	if err := json.Unmarshal(data, &info); err != nil {
		t.Fatal(err)
	}
	return info.ID
}

func TestWorkspaceGitEndpoints(t *testing.T) {
	env := newTestEnv(t)
	repo := gitRepoForTest(t)
	id := createWorkspaceSession(t, env, repo, "git-panel")

	// A working-tree change made after the Session started.
	writeTestFile(t, repo, "README.md", "one\ntwo\n")
	writeTestFile(t, repo, "new.txt", "fresh\n")

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/git", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("git status = %d: %s", resp.StatusCode, data)
	}
	var st cmsgit.Status
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.Branch != "main" || st.RepoRoot != repo {
		t.Fatalf("status = %+v", st)
	}
	if st.Additions != 2 || len(st.Files) != 2 {
		t.Fatalf("status = +%d files=%+v", st.Additions, st.Files)
	}

	diffURL := "/api/sessions/" + id + "/git/diff?path=" + url.QueryEscape("README.md")
	resp, data = env.req(t, http.MethodGet, diffURL, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("diff = %d: %s", resp.StatusCode, data)
	}
	var d cmsgit.Diff
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if !d.Available || !strings.Contains(d.Patch, "+two") || d.Status != "M" {
		t.Fatalf("diff = %+v", d)
	}

	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/git/log", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("log = %d: %s", resp.StatusCode, data)
	}
	var lg cmsgit.Log
	if err := json.Unmarshal(data, &lg); err != nil {
		t.Fatal(err)
	}
	if !lg.Available || len(lg.Commits) == 0 || lg.Commits[0].Subject != "initial" {
		t.Fatalf("log = %+v", lg)
	}

	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/files", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files = %d: %s", resp.StatusCode, data)
	}
	var files cmsgit.Files
	if err := json.Unmarshal(data, &files); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, f := range files.Files {
		got[f] = true
	}
	if !got["README.md"] || !got["new.txt"] {
		t.Fatalf("files = %v", files.Files)
	}

	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/file?path="+url.QueryEscape("README.md"), "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("file = %d: %s", resp.StatusCode, data)
	}
	var file cmsgit.File
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if !file.Available || file.Content != "one\ntwo\n" {
		t.Fatalf("file = %+v", file)
	}

	// A path outside the repository is rejected, not served.
	for _, bad := range []string{"../etc/passwd", "/etc/passwd"} {
		resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/file?path="+url.QueryEscape(bad), "")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("file %q = %d: %s, want 400", bad, resp.StatusCode, data)
		}
	}
}

func TestWorkspaceCommandsEndpoint(t *testing.T) {
	env := newTestEnv(t)
	repo := gitRepoForTest(t)
	writeTestFile(t, repo, ".claude/commands/team.md", "---\ndescription: 团队命令\n---\n")
	id := createWorkspaceSession(t, env, repo, "commands")

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/commands", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("commands = %d: %s", resp.StatusCode, data)
	}
	var body struct {
		Commands []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Source      string `json:"source"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range body.Commands {
		if c.Name == "team" {
			found = true
			if c.Source != "project" || c.Description != "团队命令" {
				t.Errorf("team = %+v", c)
			}
		}
	}
	if !found {
		t.Fatalf("team command missing: %s", data)
	}
}

func TestWorkspaceNotARepository(t *testing.T) {
	env := newTestEnv(t)
	cwd := t.TempDir()
	id := createWorkspaceSession(t, env, cwd, "plain")

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/git", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("git status = %d: %s", resp.StatusCode, data)
	}
	var st cmsgit.Status
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	if st.Available || !strings.Contains(st.Reason, "不是 Git 仓库") {
		t.Fatalf("status = %+v, want an unavailable panel state", st)
	}

	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/files", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("files = %d: %s", resp.StatusCode, data)
	}
	var files cmsgit.Files
	if err := json.Unmarshal(data, &files); err != nil {
		t.Fatal(err)
	}
	if files.Available {
		t.Fatalf("files = %+v, want unavailable", files)
	}
}

func TestWorkspacePendingTimeline(t *testing.T) {
	env := newTestEnv(t)
	cwd := t.TempDir()
	id := createWorkspaceSession(t, env, cwd, "pending")

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/timeline", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("timeline = %d: %s", resp.StatusCode, data)
	}
	var tl transcript.Timeline
	if err := json.Unmarshal(data, &tl); err != nil {
		t.Fatal(err)
	}
	if !tl.Pending || tl.Unavailable {
		t.Fatalf("timeline = %+v, want pending and not unavailable", tl)
	}
	if len(tl.Items) != 0 {
		t.Fatalf("items = %+v, want none", tl.Items)
	}
}
