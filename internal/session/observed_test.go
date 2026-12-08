package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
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
	m, _ := newTestManagerWithProjects(t, dir, func(*Session) string { return "exec sleep 30" }, projectsDir)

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
	m, _ := newTestManagerWithProjects(t, dir, func(*Session) string { return "exec sleep 30" }, projectsDir)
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

func writeObservedConversation(t *testing.T, projectsDir, projectDir, sessionID, cwd string) string {
	t.Helper()
	dir := filepath.Join(projectsDir, projectDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","sessionId":"` + sessionID + `","cwd":"` + cwd + `","uuid":"u1","parentUuid":null,"timestamp":"2026-12-08T00:00:00Z","message":{"role":"user","content":"hello"}}` + "\n" +
		`{"type":"assistant","sessionId":"` + sessionID + `","cwd":"` + cwd + `","uuid":"u2","parentUuid":"u1","timestamp":"2026-12-08T00:00:01Z","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"hi there"}]}}` + "\n"
	path := filepath.Join(dir, sessionID+".jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestObservedTimelineReadsTranscript checks that the observed Timeline reuses
// the managed Timeline view model, and that an unknown or deleted transcript is
// reported as missing rather than rendered as an empty page.
func TestObservedTimelineReadsTranscript(t *testing.T) {
	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	m, _ := newTestManagerWithProjects(t, dir, func(*Session) string { return "exec sleep 30" }, projectsDir)

	id := "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	path := writeObservedConversation(t, projectsDir, "-work-x", id, "/work/x")
	if err := m.RefreshObserved(); err != nil {
		t.Fatal(err)
	}

	tl, err := m.ObservedTimeline(id, 0, 0)
	if err != nil {
		t.Fatalf("ObservedTimeline: %v", err)
	}
	if tl.SessionID != id {
		t.Errorf("sessionId = %q, want %q", tl.SessionID, id)
	}
	if tl.Cwd != "/work/x" {
		t.Errorf("cwd = %q", tl.Cwd)
	}
	if len(tl.Items) != 2 {
		t.Fatalf("items = %+v, want the user and assistant message", tl.Items)
	}
	if tl.Items[0].Kind != "message" || tl.Items[0].Role != "user" || tl.Items[1].Role != "assistant" {
		t.Errorf("items = %+v", tl.Items)
	}

	if _, err := m.ObservedTimeline("ffffffff-ffff-4fff-8fff-ffffffffffff", 0, 0); !errors.Is(err, ErrObservedNotFound) {
		t.Fatalf("unknown ID error = %v, want ErrObservedNotFound", err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshObserved(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ObservedTimeline(id, 0, 0); !errors.Is(err, ErrObservedNotFound) {
		t.Fatalf("deleted transcript error = %v, want ErrObservedNotFound", err)
	}
}

// TestResumeObservedCreatesManagedSession checks the takeover: the new Managed
// Session keeps the observed Working Directory and Claude Session ID, the pane
// is launched in resume mode, the name follows Create's uniqueness rule, and
// the observed entry disappears from the list.
func TestResumeObservedCreatesManagedSession(t *testing.T) {
	skipWithoutTmux(t)
	type call struct {
		id     string
		resume bool
	}
	var mu sync.Mutex
	var calls []call

	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	m, _ := newTestManagerWithProjects(t, dir, func(s *Session) string {
		s.mu.Lock()
		resume := s.resume
		s.mu.Unlock()
		mu.Lock()
		calls = append(calls, call{id: s.Meta().ClaudeSessionID, resume: resume})
		mu.Unlock()
		return "exec sleep 30"
	}, projectsDir)

	ctx := context.Background()
	existing, err := m.Create(ctx, "demo", t.TempDir())
	if err != nil {
		t.Fatalf("create existing session: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), existing.Meta().ID) })

	id := "12121212-1212-4212-8212-121212121212"
	workDir := t.TempDir()
	writeObservedConversation(t, projectsDir, "-work-resume", id, workDir)
	if err := m.RefreshObserved(); err != nil {
		t.Fatal(err)
	}

	s, err := m.ResumeObserved(ctx, id, "demo")
	if err != nil {
		t.Fatalf("ResumeObserved: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })

	meta := s.Meta()
	if meta.ClaudeSessionID != id {
		t.Errorf("Claude Session ID = %q, want %q", meta.ClaudeSessionID, id)
	}
	if meta.Cwd != workDir {
		t.Errorf("cwd = %q, want %q", meta.Cwd, workDir)
	}
	if meta.Name != "demo-2" {
		t.Errorf("name = %q, want demo-2 (Create's uniqueness rule)", meta.Name)
	}
	s.mu.Lock()
	resume := s.resume
	s.mu.Unlock()
	if !resume {
		t.Fatal("resumed Session did not keep resume mode")
	}

	mu.Lock()
	last := calls[len(calls)-1]
	mu.Unlock()
	if !last.resume || last.id != id {
		t.Fatalf("pane call = %+v, want resume with %s", last, id)
	}

	observed := m.Observed()
	for _, o := range observed {
		if o.ClaudeSessionID == id {
			t.Fatalf("taken-over session is still observed: %+v", o)
		}
	}

	// A second takeover of the same conversation is refused, not silently
	// started twice.
	if _, err := m.ResumeObserved(ctx, id, ""); !errors.Is(err, ErrObservedResumed) {
		t.Fatalf("second resume error = %v, want ErrObservedResumed", err)
	}
}

// TestResumeObservedErrors covers the client mistakes: an unknown ID, a missing
// cwd, a nonexistent cwd, and a transcript that disappeared.
func TestResumeObservedErrors(t *testing.T) {
	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	m, _ := newTestManagerWithProjects(t, dir, func(*Session) string { return "exec sleep 30" }, projectsDir)

	if _, err := m.ResumeObserved(context.Background(), "missing", ""); !errors.Is(err, ErrObservedNotFound) {
		t.Fatalf("unknown ID error = %v, want ErrObservedNotFound", err)
	}

	noCwdID := "13131313-1313-4313-8313-131313131313"
	writeObservedTranscript(t, projectsDir, "-work-no-cwd", noCwdID, "", "")
	if err := m.RefreshObserved(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResumeObserved(context.Background(), noCwdID, ""); !errors.Is(err, ErrObservedCwd) {
		t.Fatalf("missing cwd error = %v, want ErrObservedCwd", err)
	}

	goneCwdID := "14141414-1414-4414-8414-141414141414"
	writeObservedConversation(t, projectsDir, "-work-gone", goneCwdID, filepath.Join(dir, "gone"))
	if err := m.RefreshObserved(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResumeObserved(context.Background(), goneCwdID, ""); !errors.Is(err, ErrObservedCwd) {
		t.Fatalf("nonexistent cwd error = %v, want ErrObservedCwd", err)
	}

	removedID := "15151515-1515-4515-8515-151515151515"
	path := filepath.Join(projectsDir, "-work-removed", removedID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	writeObservedConversation(t, projectsDir, "-work-removed", removedID, t.TempDir())
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := m.ResumeObserved(context.Background(), removedID, ""); !errors.Is(err, ErrObservedNotFound) {
		t.Fatalf("removed transcript error = %v, want ErrObservedNotFound", err)
	}
}

// TestCreateResumedRestartKeepsConversation checks the takeover's future: the
// resumed Claude Session ID survives a resume restart, while "new conversation"
// replaces it with a fresh ID.
func TestCreateResumedRestartKeepsConversation(t *testing.T) {
	skipWithoutTmux(t)
	type call struct {
		id     string
		resume bool
	}
	var mu sync.Mutex
	var calls []call

	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	m, _ := newTestManagerWithProjects(t, dir, func(s *Session) string {
		s.mu.Lock()
		resume := s.resume
		s.mu.Unlock()
		mu.Lock()
		calls = append(calls, call{id: s.Meta().ClaudeSessionID, resume: resume})
		mu.Unlock()
		return "exec sleep 0.2"
	}, projectsDir)

	ctx := context.Background()
	id := "16161616-1616-4616-8616-161616161616"
	workDir := t.TempDir()
	writeObservedConversation(t, projectsDir, "-work-restart", id, workDir)
	if err := m.RefreshObserved(); err != nil {
		t.Fatal(err)
	}

	s, err := m.ResumeObserved(ctx, id, "续开")
	if err != nil {
		t.Fatalf("ResumeObserved: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })
	waitExited(t, s)

	if err := m.Restart(ctx, s.Meta().ID, true); err != nil {
		t.Fatalf("resume restart: %v", err)
	}
	if got := s.Meta().ClaudeSessionID; got != id {
		t.Fatalf("resume restart changed the Claude Session ID: %q, want %q", got, id)
	}
	waitExited(t, s)

	if err := m.Restart(ctx, s.Meta().ID, false); err != nil {
		t.Fatalf("new-conversation restart: %v", err)
	}
	newID := s.Meta().ClaudeSessionID
	if newID == id {
		t.Fatalf("new conversation kept the resumed Claude Session ID %q", id)
	}
	waitExited(t, s)

	mu.Lock()
	defer mu.Unlock()
	want := []call{
		{id: id, resume: true},     // resume takeover
		{id: id, resume: true},     // restart with resume
		{id: newID, resume: false}, // new conversation
	}
	if len(calls) != len(want) {
		t.Fatalf("pane calls = %+v, want %+v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("pane call %d = %+v, want %+v", i, calls[i], want[i])
		}
	}
}
