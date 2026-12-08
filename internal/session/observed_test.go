package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeObservedTranscript writes a minimal main transcript under an encoded
// project directory and returns its path.
func writeObservedTranscript(t *testing.T, projectsDir, projectDir, sessionID, cwd, title string) string {
	t.Helper()
	dir := filepath.Join(projectsDir, projectDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"mode","mode":"normal","sessionId":"` + sessionID + `"}` + "\n"
	if cwd != "" {
		body += `{"type":"user","sessionId":"` + sessionID + `","cwd":"` + cwd + `","uuid":"u1","message":{"role":"user","content":"hi"}}` + "\n"
	}
	if title != "" {
		body += `{"type":"ai-title","aiTitle":"` + title + `","sessionId":"` + sessionID + `"}` + "\n"
	}
	path := filepath.Join(dir, sessionID+".jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func setManagedClaudeID(s *Session, id string) {
	s.mu.Lock()
	s.meta.ClaudeSessionID = id
	s.mu.Unlock()
}

// TestObservedListsFilesAndExcludesManaged covers the Observed Session list:
// transcripts become Observed records, a managed Session's Claude Session ID
// disappears from the list, and active is derived from the file mtime.
func TestObservedListsFilesAndExcludesManaged(t *testing.T) {
	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	m, _ := newTestManagerAt(t, dir)
	m.opts.ProjectsDir = projectsDir
	m.initObserved()

	recentID := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	oldID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	managedID := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"

	recentPath := writeObservedTranscript(t, projectsDir, "-work-observed-a", recentID, "/work/observed-a", "最近的外部会话")
	writeObservedTranscript(t, projectsDir, "-work-observed-b", oldID, "/work/observed-b", "旧的会话")
	writeObservedTranscript(t, projectsDir, "-work-managed", managedID, "/work/managed", "已托管")

	now := time.Now()
	if err := os.Chtimes(recentPath, now, now); err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(projectsDir, "-work-observed-b", oldID+".jsonl")
	if err := os.Chtimes(oldPath, now.Add(-time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}

	// A managed Session owns this transcript, so it is not Observed.
	managed := addSession(t, m, "managed", "/work/managed", false, now)
	setManagedClaudeID(managed, managedID)

	if err := m.RefreshObserved(); err != nil {
		t.Fatalf("RefreshObserved: %v", err)
	}
	got := m.Observed()
	if len(got) != 2 {
		t.Fatalf("Observed = %d entries, want 2: %+v", len(got), got)
	}
	byID := make(map[string]ObservedInfo, len(got))
	for _, o := range got {
		byID[o.ClaudeSessionID] = o
	}
	if _, ok := byID[managedID]; ok {
		t.Fatalf("managed Claude Session ID is still listed: %+v", byID[managedID])
	}
	recent := byID[recentID]
	if recent.Cwd != "/work/observed-a" || recent.Name != "最近的外部会话" {
		t.Errorf("recent entry = %+v", recent)
	}
	if !recent.Active {
		t.Errorf("recent entry active = false, want true (mtime is fresh)")
	}
	if recent.Size <= 0 {
		t.Errorf("recent size = %d, want the file size", recent.Size)
	}
	old := byID[oldID]
	if old.Active {
		t.Errorf("old entry active = true, want false (mtime is an hour old)")
	}
}

// TestObservedRefreshPicksUpNewTranscripts starts the watcher/poller and then
// creates a transcript: the list must notice it without a manual refresh. The
// wait is bounded so a broken watcher fails the test instead of hanging.
func TestObservedRefreshPicksUpNewTranscripts(t *testing.T) {
	oldInterval := observedPollInterval
	observedPollInterval = 20 * time.Millisecond
	t.Cleanup(func() { observedPollInterval = oldInterval })

	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	if err := os.MkdirAll(projectsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	m, _ := newTestManagerAt(t, dir)
	m.opts.ProjectsDir = projectsDir
	m.initObserved()
	m.StartObserved()
	t.Cleanup(m.Shutdown)

	id := "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
	writeObservedTranscript(t, projectsDir, "-work-later", id, "/work/later", "后来出现")

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if len(m.Observed()) == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("观察会话列表没有在时限内发现新的 Transcript")
}
