package transcript

import (
	"os"
	"testing"
	"time"
)

const cacheSessionID = "99999999-9999-4999-8999-999999999999"

// writeCacheTranscript writes a transcript with the given cwd and a fixed title.
// The two cwds used below have the same byte length, so a rewrite can keep the
// file size unchanged.
func writeCacheTranscript(t *testing.T, projectsDir, cwd string) string {
	t.Helper()
	return writeJSONL(t, projectsDir, "-cache-project", cacheSessionID+".jsonl",
		`{"type":"mode","mode":"normal","sessionId":"`+cacheSessionID+`"}`,
		`{"type":"user","sessionId":"`+cacheSessionID+`","cwd":"`+cwd+`","uuid":"u1","parentUuid":null,"message":{"role":"user","content":"hi"}}`,
		`{"type":"ai-title","aiTitle":"缓存标题","sessionId":"`+cacheSessionID+`"}`,
	)
}

// TestScanWithPreviousReusesUnchangedMetadata is the regression for the
// continuous refresh cost: the file body is rewritten with a different cwd, but
// the same size and mtime are restored, so ScanWithPrevious must reuse the
// cached cwd/name instead of re-reading it. A fresh Scan proves the body really
// changed.
func TestScanWithPreviousReusesUnchangedMetadata(t *testing.T) {
	projectsDir := t.TempDir()
	const (
		originalCwd = "/work/original"
		changedCwd  = "/work/changed!"
	)
	if len(originalCwd) != len(changedCwd) {
		t.Fatal("test fixture cwds must have equal length to keep the file size unchanged")
	}

	path := writeCacheTranscript(t, projectsDir, originalCwd)
	first, err := Scan(projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("Scan = %+v, want one transcript", first)
	}
	orig := first[0]
	if orig.Cwd != originalCwd || orig.Name != "缓存标题" {
		t.Fatalf("first scan = %+v", orig)
	}

	writeCacheTranscript(t, projectsDir, changedCwd)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Size() != orig.Size {
		t.Fatalf("rewritten size = %d, want the original %d", st.Size(), orig.Size)
	}
	if err := os.Chtimes(path, orig.UpdatedAt, orig.UpdatedAt); err != nil {
		t.Fatal(err)
	}

	second, err := ScanWithPrevious(projectsDir, first)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 {
		t.Fatalf("ScanWithPrevious = %+v", second)
	}
	got := second[0]
	if got.Cwd != originalCwd {
		t.Fatalf("cached cwd = %q, want %q (the unchanged file must not be re-read)", got.Cwd, originalCwd)
	}
	if got.Name != "缓存标题" {
		t.Fatalf("cached name = %q, want the cached title", got.Name)
	}

	fresh, err := Scan(projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	if fresh[0].Cwd != changedCwd {
		t.Fatalf("fresh Scan cwd = %q, want the rewritten %q; the file body did change", fresh[0].Cwd, changedCwd)
	}
}

// TestScanWithPreviousRereadsWhenFileChanges checks the other half of the
// cache contract: a changed mtime invalidates the entry even when the size is
// the same.
func TestScanWithPreviousRereadsWhenFileChanges(t *testing.T) {
	projectsDir := t.TempDir()
	const (
		originalCwd = "/work/original"
		changedCwd  = "/work/changed!"
	)
	path := writeCacheTranscript(t, projectsDir, originalCwd)
	first, err := Scan(projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("Scan = %+v", first)
	}

	writeCacheTranscript(t, projectsDir, changedCwd)
	future := first[0].UpdatedAt.Add(time.Hour)
	if err := os.Chtimes(path, future, future); err != nil {
		t.Fatal(err)
	}

	second, err := ScanWithPrevious(projectsDir, first)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].Cwd != changedCwd {
		t.Fatalf("ScanWithPrevious = %+v, want the rewritten cwd %q", second, changedCwd)
	}
	if second[0].UpdatedAt.UnixNano() != future.UnixNano() {
		t.Fatalf("updatedAt = %v, want the new mtime %v", second[0].UpdatedAt, future)
	}
}
