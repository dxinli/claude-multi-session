package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dxinli/claude-multi-session/internal/session"
)

// png1x1 is a valid 1×1 transparent PNG.
var png1x1, _ = base64.StdEncoding.DecodeString(
	"iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")

func newUploadSession(t *testing.T, env *testEnv) (*session.Session, string) {
	t.Helper()
	cwd := t.TempDir()
	sess, err := env.mgr.Create(context.Background(), "upload", cwd)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })
	return sess, cwd
}

func uploadRequest(t *testing.T, env *testEnv, sessionID, filename, contentType string, data []byte) (*http.Response, []byte) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost,
		env.srvURL+"/api/sessions/"+sessionID+"/uploads", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Cookie", env.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

func TestUploadImageStoresReadablePath(t *testing.T) {
	env := newTestEnv(t)
	sess, cwd := newUploadSession(t, env)

	resp, body := uploadRequest(t, env, sess.Meta().ID, "../../shot.png", "", png1x1)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d, body = %s", resp.StatusCode, body)
	}
	var got uploadResponse
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode response: %v (%s)", err, body)
	}
	if !filepath.IsAbs(got.Path) {
		t.Fatalf("path = %q, want absolute", got.Path)
	}
	rel, err := filepath.Rel(cwd, got.Path)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("path = %q is outside cwd %q (rel %q, err %v)", got.Path, cwd, rel, err)
	}
	if !strings.Contains(rel, filepath.Join(".claude-multi-session", "uploads")) {
		t.Fatalf("path = %q, want under .claude-multi-session/uploads", rel)
	}
	if got.Mime != "image/png" || got.Size != int64(len(png1x1)) {
		t.Fatalf("response = %+v, want image/png/%d", got, len(png1x1))
	}
	if strings.Contains(got.Name, "..") || strings.ContainsAny(got.Name, `/\`) {
		t.Fatalf("name = %q was not sanitized", got.Name)
	}
	data, err := os.ReadFile(got.Path)
	if err != nil {
		t.Fatalf("read uploaded file: %v", err)
	}
	if !bytes.Equal(data, png1x1) {
		t.Fatal("uploaded bytes differ from the request")
	}
	info, err := os.Stat(got.Path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 0600", info.Mode().Perm())
	}
}

func TestUploadIsIgnoredByGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git 不可用")
	}
	env := newTestEnv(t)
	sess, cwd := newUploadSession(t, env)
	if out, err := exec.Command("git", "init", "-q", cwd).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}
	resp, body := uploadRequest(t, env, sess.Meta().ID, "shot.png", "", png1x1)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d, body = %s", resp.StatusCode, body)
	}
	out, err := exec.Command("git", "-C", cwd, "status", "--porcelain", "--untracked-files=all").CombinedOutput()
	if err != nil {
		t.Fatalf("git status: %v (%s)", err, out)
	}
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("upload polluted git status:\n%s", out)
	}
}

func TestUploadRejectsNonImage(t *testing.T) {
	env := newTestEnv(t)
	sess, _ := newUploadSession(t, env)

	resp, body := uploadRequest(t, env, sess.Meta().ID, "notes.txt", "", []byte("hello"))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("upload status = %d, want 400; body = %s", resp.StatusCode, body)
	}
}

func TestUploadRejectsOversize(t *testing.T) {
	env := newTestEnv(t)
	sess, _ := newUploadSession(t, env)

	big := make([]byte, maxUploadImageBytes+1)
	copy(big, png1x1)
	resp, body := uploadRequest(t, env, sess.Meta().ID, "big.png", "", big)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("upload status = %d, want 413; body = %s", resp.StatusCode, body)
	}
}

func TestUploadUnknownSessionAndAuth(t *testing.T) {
	env := newTestEnv(t)
	resp, body := uploadRequest(t, env, "no-such-session", "a.png", "", png1x1)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown session status = %d, want 404; body = %s", resp.StatusCode, body)
	}

	// No cookie: the auth wrapper rejects before the handler.
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", "a.png")
	_, _ = part.Write(png1x1)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, env.srvURL+"/api/sessions/x/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp2.StatusCode)
	}
}

func TestUploadMissingFileField(t *testing.T) {
	env := newTestEnv(t)
	sess, _ := newUploadSession(t, env)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("other", "x")
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost,
		env.srvURL+"/api/sessions/"+sess.Meta().ID+"/uploads", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Cookie", env.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing file status = %d, want 400", resp.StatusCode)
	}
}

func TestUploadRejectsSymlinkTraversal(t *testing.T) {
	env := newTestEnv(t)
	sess, cwd := newUploadSession(t, env)
	// Make the uploads directory a symlink pointing outside cwd. MkdirAll
	// follows it, but the final path must still be inside the Session cwd.
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, ".claude-multi-session"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(cwd, ".claude-multi-session", "uploads")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	resp, body := uploadRequest(t, env, sess.Meta().ID, "a.png", "", png1x1)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("symlinked uploads status = %d, want 400; body = %s", resp.StatusCode, body)
	}
}
