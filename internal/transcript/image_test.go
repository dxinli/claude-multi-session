package transcript

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// tinyPNG is a valid 1×1 transparent PNG. The same fixture the upload tests
// use; image extraction only needs bytes that survive a base64 round trip.
const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func imageBlock() map[string]any {
	return map[string]any{
		"type": "image",
		"source": map[string]any{
			"type":       "base64",
			"media_type": "image/png",
			"data":       tinyPNG,
		},
	}
}

func imageEvent(uuid, parent string, sidechain, meta bool, blocks ...any) map[string]any {
	ev := map[string]any{
		"type":        "user",
		"uuid":        uuid,
		"parentUuid":  parent,
		"isSidechain": sidechain,
		"isMeta":      meta,
		"origin":      map[string]any{"kind": "human"},
		"timestamp":   "2026-12-10T12:00:00Z",
		"message": map[string]any{
			"role":    "user",
			"content": blocks,
		},
	}
	if parent == "" {
		delete(ev, "parentUuid")
	}
	return ev
}

func assistantEvent(uuid, parent string) map[string]any {
	return map[string]any{
		"type":       "assistant",
		"uuid":       uuid,
		"parentUuid": parent,
		"message": map[string]any{
			"role":    "assistant",
			"content": []any{map[string]any{"type": "text", "text": "回答"}},
		},
	}
}

func writeImageTranscript(t *testing.T) string {
	t.Helper()
	lines := []any{
		imageEvent("u1", "", false, false,
			map[string]any{"type": "text", "text": "第一张"},
			imageBlock()),
		assistantEvent("a1", "u1"),
		imageEvent("u2", "a1", false, false, imageBlock()),
		// A rewound prompt. It is still in the file, but a2 is the newest line
		// and descends from u2, so u3 is not on the active branch.
		imageEvent("u3", "a1", false, false, imageBlock()),
		assistantEvent("a2", "u2"),
		// A tool result image: user-shaped, but not a human prompt.
		map[string]any{
			"type":       "user",
			"uuid":       "u4",
			"parentUuid": "a1",
			"message": map[string]any{
				"role": "user",
				"content": []any{map[string]any{
					"type":        "tool_result",
					"tool_use_id": "tool-1",
					"content":     []any{imageBlock()},
				}},
			},
		},
		// A subagent image, also not part of the main conversation.
		imageEvent("s1", "u1", true, false, imageBlock()),
		// A meta event with an image, not a human prompt. It descends from the
		// active answer so it does not become the branch tip by itself.
		imageEvent("m1", "a2", false, true, imageBlock()),
	}

	path := filepath.Join(t.TempDir(), "images.jsonl")
	var buf bytes.Buffer
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(data)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListImagesReturnsHumanPromptsNewestFirst(t *testing.T) {
	path := writeImageTranscript(t)
	images, err := ListImages(path, 0)
	if err != nil {
		t.Fatalf("ListImages: %v", err)
	}
	if len(images) != 2 {
		t.Fatalf("images = %+v, want the two active human prompts", images)
	}
	if images[0].Message != "" || images[1].Message != "第一张" {
		t.Fatalf("captions = %q, %q; want the newest first and the text beside the image",
			images[0].Message, images[1].Message)
	}
	for _, im := range images {
		if im.MediaType != "image/png" {
			t.Fatalf("mediaType = %q, want image/png", im.MediaType)
		}
		if im.Size != int64(len(mustDecode(t, tinyPNG))) {
			t.Fatalf("size = %d, want %d", im.Size, len(mustDecode(t, tinyPNG)))
		}
		if im.ID == "" || im.Timestamp == "" {
			t.Fatalf("image lacks id/timestamp: %+v", im)
		}
	}
	if images[0].ID == images[1].ID {
		t.Fatalf("image IDs collide: %+v", images)
	}
}

func TestListImagesHonorsLimit(t *testing.T) {
	path := writeImageTranscript(t)
	all, err := ListImages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	one, err := ListImages(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(one) != 1 {
		t.Fatalf("len = %d, want 1", len(one))
	}
	if one[0].ID != all[0].ID {
		t.Fatalf("limited list = %+v, want the newest image %+v", one, all[0])
	}
}

func TestReadImageDecodesPromptImage(t *testing.T) {
	path := writeImageTranscript(t)
	images, err := ListImages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := mustDecode(t, tinyPNG)
	for _, im := range images {
		data, mediaType, err := ReadImage(path, im.ID)
		if err != nil {
			t.Fatalf("ReadImage(%s): %v", im.ID, err)
		}
		if mediaType != "image/png" {
			t.Fatalf("mediaType = %q, want image/png", mediaType)
		}
		if !bytes.Equal(data, want) {
			t.Fatalf("data for %s differs from the transcript bytes", im.ID)
		}
	}
}

func TestReadImageRejectsUnknownAndNonPromptIDs(t *testing.T) {
	path := writeImageTranscript(t)
	// The tool result is not listed, so its offset/index must not be readable
	// even if a caller can guess the encoding.
	for _, id := range []string{
		"",
		"img-0-0",
		"img-999999-0",
		"img-abc-0",
		"img-0-abc",
		"../img-0-0",
		"img-0-0-0",
	} {
		if _, _, err := ReadImage(path, id); !errors.Is(err, ErrImageNotFound) {
			t.Errorf("ReadImage(%q) error = %v, want ErrImageNotFound", id, err)
		}
	}
}

func TestBuildImagesMissingTranscriptIsEmpty(t *testing.T) {
	images := BuildImages(Options{
		ProjectsDir: t.TempDir(),
		Cwd:         "/work/missing",
		SessionID:   "77777777-7777-4777-8777-777777777777",
	})
	if images == nil || len(images) != 0 {
		t.Fatalf("images = %#v, want an empty non-nil list", images)
	}
}

func TestBuildImagesWithoutClaudeSessionIDIsEmpty(t *testing.T) {
	images := BuildImages(Options{ProjectsDir: t.TempDir(), Cwd: "/work/x"})
	if images == nil || len(images) != 0 {
		t.Fatalf("images = %#v, want an empty non-nil list", images)
	}
}

func mustDecode(t *testing.T, s string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
