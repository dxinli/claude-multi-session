package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

func imageJSON(data string, mediaType string) map[string]any {
	return map[string]any{
		"type": "image",
		"source": map[string]any{
			"type":       "base64",
			"media_type": mediaType,
			"data":       data,
		},
	}
}

func writeImageTranscript(t *testing.T, env *testEnv, sess *session.Session) {
	t.Helper()
	lines := []any{
		map[string]any{
			"type": "user", "uuid": "u1",
			"origin":    map[string]any{"kind": "human"},
			"timestamp": "2026-12-10T12:00:00Z",
			"message": map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "第一张"},
				imageJSON(pngBase64(), "image/png"),
			}},
		},
		map[string]any{
			"type": "assistant", "uuid": "a1", "parentUuid": "u1",
			"message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": "回答"},
			}},
		},
		map[string]any{
			"type": "user", "uuid": "u2", "parentUuid": "a1",
			"origin":    map[string]any{"kind": "human"},
			"timestamp": "2026-12-10T12:01:00Z",
			"message": map[string]any{"role": "user", "content": []any{
				imageJSON(pngBase64(), "image/png"),
			}},
		},
		map[string]any{
			"type": "assistant", "uuid": "a2", "parentUuid": "u2",
			"message": map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": "回答"},
			}},
		},
		// A tool result image must not appear: it was not inserted by a human.
		map[string]any{
			"type": "user", "uuid": "u3", "parentUuid": "a1",
			"message": map[string]any{"role": "user", "content": []any{
				map[string]any{
					"type": "tool_result", "tool_use_id": "tool-1",
					"content": []any{imageJSON(pngBase64(), "image/png")},
				},
			}},
		},
		// An unsupported media type is skipped instead of being served with a
		// content type the browser might interpret as markup.
		map[string]any{
			"type": "user", "uuid": "u4", "parentUuid": "a2",
			"origin": map[string]any{"kind": "human"},
			"message": map[string]any{"role": "user", "content": []any{
				imageJSON(pngBase64(), "image/svg+xml"),
			}},
		},
	}

	var buf bytes.Buffer
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	dir := filepath.Join(env.projectsDir, transcript.EncodeProjectDir(sess.Meta().Cwd))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, sess.Meta().ClaudeSessionID+".jsonl")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// pngBase64 avoids importing the transcript test's constant; the same 1×1 PNG
// is used by the upload tests.
func pngBase64() string {
	return "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
}

func TestImagesEndpointListsHumanPromptImages(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "images", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })
	writeImageTranscript(t, env, sess)
	id := sess.Meta().ID

	// Unauthenticated is rejected before any transcript work.
	resp, _ := http.Get(env.srvURL + "/api/sessions/" + id + "/images")
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated images = %d, want 401", resp.StatusCode)
	}

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/images", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("images = %d (%s), want 200", resp.StatusCode, data)
	}
	var got imagesResponse
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("decode images %q: %v", data, err)
	}
	if len(got.Images) != 2 {
		t.Fatalf("images = %+v, want the two human prompt images", got.Images)
	}
	if got.Images[0].Message != "" || got.Images[1].Message != "第一张" {
		t.Fatalf("captions = %q, %q; want newest first and the prompt text", got.Images[0].Message, got.Images[1].Message)
	}
	for _, im := range got.Images {
		if im.MediaType != "image/png" || im.Size != int64(len(png1x1)) {
			t.Fatalf("image = %+v, want image/png/%d", im, len(png1x1))
		}
	}

	// limit is applied newest-first.
	resp, data = env.req(t, http.MethodGet, "/api/sessions/"+id+"/images?limit=1", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("limited images = %d (%s)", resp.StatusCode, data)
	}
	var limited imagesResponse
	if err := json.Unmarshal(data, &limited); err != nil {
		t.Fatal(err)
	}
	if len(limited.Images) != 1 || limited.Images[0].ID != got.Images[0].ID {
		t.Fatalf("limited images = %+v, want only the newest", limited.Images)
	}
}

func TestImageEndpointServesDecodedBytes(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "images", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })
	writeImageTranscript(t, env, sess)
	id := sess.Meta().ID

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+id+"/images", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("images = %d (%s)", resp.StatusCode, data)
	}
	var list imagesResponse
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Images) == 0 {
		t.Fatal("no images to fetch")
	}

	resp, body := env.req(t, http.MethodGet,
		"/api/sessions/"+id+"/images/"+list.Images[0].ID, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("image = %d (%s), want 200", resp.StatusCode, body)
	}
	if got := resp.Header.Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if !bytes.Equal(body, png1x1) {
		t.Fatalf("image bytes differ: got %d bytes", len(body))
	}

	for _, path := range []string{
		"/api/sessions/" + id + "/images/img-0-0",
		"/api/sessions/" + id + "/images/not-an-id",
		"/api/sessions/does-not-exist/images/" + list.Images[0].ID,
	} {
		resp, data := env.req(t, http.MethodGet, path, "")
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s = %d (%s), want 404", path, resp.StatusCode, data)
		}
	}
}

func TestImagesEndpointWithoutTranscriptIsEmpty(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "pending", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })

	resp, data := env.req(t, http.MethodGet, "/api/sessions/"+sess.Meta().ID+"/images", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("images = %d (%s), want 200 empty", resp.StatusCode, data)
	}
	var got imagesResponse
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Images == nil || len(got.Images) != 0 {
		t.Fatalf("images = %#v, want an empty list", got.Images)
	}
}

func TestImagesEndpointRejectsBadLimit(t *testing.T) {
	env := newTestEnv(t)
	sess, err := env.mgr.Create(context.Background(), "badlimit", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = env.mgr.Close(context.Background(), sess.Meta().ID) })

	resp, data := env.req(t, http.MethodGet,
		"/api/sessions/"+sess.Meta().ID+"/images?limit=-1", "")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("limit=-1 = %d (%s), want 400", resp.StatusCode, data)
	}
}
