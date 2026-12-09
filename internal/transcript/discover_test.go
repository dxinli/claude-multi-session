package transcript

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeJSONL writes one transcript file into projectDir, creating the encoded
// project directory when needed. Lines are written verbatim.
func writeJSONL(t *testing.T, projectsDir, projectDir, name string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(projectsDir, projectDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	data := ""
	for _, line := range lines {
		data += line + "\n"
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestScanDiscoverableSessions covers the discovery contract: only top-level
// *.jsonl files are transcripts, the cwd is read from the event body rather
// than the encoded directory name, a missing cwd is tolerated, and subagent
// transcripts are ignored.
func TestScanDiscoverableSessions(t *testing.T) {
	projectsDir := t.TempDir()

	// The encoded directory name says nothing about the real cwd; discovery
	// must use the cwd field inside the events.
	writeJSONL(t, projectsDir, "-home-sakura-code-project-demo",
		"11111111-1111-4111-8111-111111111111.jsonl",
		`{"type":"mode","mode":"normal","sessionId":"11111111-1111-4111-8111-111111111111"}`,
		`{"type":"user","sessionId":"11111111-1111-4111-8111-111111111111","cwd":"/home/sakura/code/project/demo","uuid":"u1","parentUuid":null,"message":{"role":"user","content":"hello"}}`,
		`{"type":"ai-title","aiTitle":"演示会话","sessionId":"11111111-1111-4111-8111-111111111111"}`,
	)

	// A transcript whose events never contain cwd is still listed, with an
	// empty cwd; resume will reject it later instead of guessing.
	writeJSONL(t, projectsDir, "-tmp-no-cwd",
		"22222222-2222-4222-8222-222222222222.jsonl",
		`{"type":"mode","mode":"normal","sessionId":"22222222-2222-4222-8222-222222222222"}`,
	)

	// Subagent transcripts live under <sessionId>/subagents/ and are not
	// Observed Sessions of their own.
	if err := os.MkdirAll(filepath.Join(projectsDir, "-tmp-sub", "33333333-3333-4333-8333-333333333333", "subagents"), 0o700); err != nil {
		t.Fatal(err)
	}
	subPath := filepath.Join(projectsDir, "-tmp-sub", "33333333-3333-4333-8333-333333333333", "subagents", "agent-abc.jsonl")
	if err := os.WriteFile(subPath, []byte(`{"type":"user","cwd":"/tmp/sub","isSidechain":true}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Non-jsonl files in a project directory are not transcripts.
	writeJSONL(t, projectsDir, "-tmp-other", "notes.txt", "not a transcript")
	// A top-level file named like a subagent transcript is skipped defensively.
	writeJSONL(t, projectsDir, "-tmp-other", "agent-def.jsonl", `{"type":"user","cwd":"/tmp/agent"}`)

	got, err := Scan(projectsDir)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Scan found %d files, want 2: %+v", len(got), got)
	}
	byID := make(map[string]ObservedFile, len(got))
	for _, f := range got {
		byID[f.SessionID] = f
	}
	first, ok := byID["11111111-1111-4111-8111-111111111111"]
	if !ok {
		t.Fatalf("missing first session: %+v", got)
	}
	if first.Cwd != "/home/sakura/code/project/demo" {
		t.Errorf("cwd = %q, want the cwd event body", first.Cwd)
	}
	if first.Name != "演示会话" {
		t.Errorf("name = %q, want the ai-title", first.Name)
	}
	if first.Slug != "-home-sakura-code-project-demo" {
		t.Errorf("slug = %q, want the project directory", first.Slug)
	}
	if first.Size <= 0 {
		t.Errorf("size = %d, want the file size", first.Size)
	}

	second := byID["22222222-2222-4222-8222-222222222222"]
	if second.Cwd != "" {
		t.Errorf("cwd of a transcript without a cwd event = %q, want empty", second.Cwd)
	}
}

// TestScanDedupesByNewestFile covers a transcript file that moved between
// project directories: the same Claude Session ID appears twice, and the newer
// file wins.
func TestScanDedupesByNewestFile(t *testing.T) {
	projectsDir := t.TempDir()
	id := "44444444-4444-4444-8444-444444444444"
	oldPath := writeJSONL(t, projectsDir, "-project-old", id+".jsonl",
		`{"type":"user","cwd":"/work/old","sessionId":"`+id+`"}`)
	newPath := writeJSONL(t, projectsDir, "-project-new", id+".jsonl",
		`{"type":"user","cwd":"/work/new","sessionId":"`+id+`"}`)

	now := time.Now()
	if err := os.Chtimes(oldPath, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newPath, now, now); err != nil {
		t.Fatal(err)
	}

	got, err := Scan(projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Scan found %d transcripts, want one deduped session: %+v", len(got), got)
	}
	if got[0].Path != newPath || got[0].Cwd != "/work/new" {
		t.Fatalf("dedupe chose %+v, want the newest file %s", got[0], newPath)
	}
}

// TestScanMissingProjectsDirIsEmpty checks that a missing projects directory
// is a normal empty state, not a fatal scan error.
func TestScanMissingProjectsDirIsEmpty(t *testing.T) {
	got, err := Scan(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("Scan of a missing directory: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Scan returned %d files from a missing directory", len(got))
	}
}

// TestScanStaticObservedFixtures runs Scan over the checked-in fixture tree.
// It covers encoded project directories, a transcript without cwd, subagent
// exclusion and a duplicated Session ID; the duplicate's mtimes are set after
// copying so the newest-file rule has a deterministic outcome.
func TestScanStaticObservedFixtures(t *testing.T) {
	dst := t.TempDir()
	if err := os.CopyFS(dst, os.DirFS(filepath.Join("testdata", "observed"))); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	oldPath := filepath.Join(dst, "-tmp-observed-dup-old", "dddddddd-dddd-4ddd-8ddd-dddddddddddd.jsonl")
	newPath := filepath.Join(dst, "-tmp-observed-dup-new", "dddddddd-dddd-4ddd-8ddd-dddddddddddd.jsonl")
	if err := os.Chtimes(oldPath, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(newPath, now, now); err != nil {
		t.Fatal(err)
	}

	got, err := Scan(dst)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("Scan found %d sessions, want 3 (subagent excluded, duplicate merged): %+v", len(got), got)
	}
	byID := make(map[string]ObservedFile, len(got))
	for _, f := range got {
		byID[f.SessionID] = f
	}
	main := byID["aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"]
	if main.Cwd != "/home/sakura/code/project/observed-demo" || main.Name != "静态观察会话" {
		t.Errorf("static main fixture = %+v", main)
	}
	if main.Slug != "-home-sakura-code-project-observed-demo" {
		t.Errorf("slug = %q", main.Slug)
	}
	if _, ok := byID["cccccccc-cccc-4ccc-8ccc-cccccccccccc"]; ok {
		t.Fatal("subagent session was discovered as an Observed Session")
	}
	dup := byID["dddddddd-dddd-4ddd-8ddd-dddddddddddd"]
	if dup.Cwd != "/work/dup-new" || dup.Path != newPath {
		t.Fatalf("duplicate chosen = %+v, want the newest file %s", dup, newPath)
	}
}
