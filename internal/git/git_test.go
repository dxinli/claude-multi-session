package git_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cmsgit "github.com/dxinli/claude-multi-session/internal/git"
)

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func newRepo(t *testing.T) string {
	t.Helper()
	requireGit(t)
	dir := t.TempDir()
	runGit(t, dir, "init", "-q", "-b", "main")
	return dir
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "-m", msg)
}

func runner() *cmsgit.Runner {
	return &cmsgit.Runner{Timeout: 10 * time.Second}
}

func TestStatusDirtyWorkingTree(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "README.md", "one\n")
	writeFile(t, dir, ".gitignore", "ignored.txt\n")
	commitAll(t, dir, "initial")

	writeFile(t, dir, "README.md", "one\ntwo\n")
	writeFile(t, dir, "new.txt", "a\nb\n")
	writeFile(t, dir, "ignored.txt", "secret\n")

	st := runner().Status(context.Background(), dir)
	if !st.Available {
		t.Fatalf("Status unavailable: %s", st.Reason)
	}
	if st.Branch != "main" || st.Detached {
		t.Fatalf("branch = %q detached=%v, want main", st.Branch, st.Detached)
	}
	if st.Head == "" {
		t.Fatal("Head is empty")
	}
	if st.Additions != 3 || st.Deletions != 0 {
		t.Fatalf("diffstat = +%d -%d, want +3 -0", st.Additions, st.Deletions)
	}
	want := map[string]string{"README.md": "M", "new.txt": "U"}
	if len(st.Files) != len(want) {
		t.Fatalf("files = %+v, want %v", st.Files, want)
	}
	for _, f := range st.Files {
		if want[f.Path] != f.Status {
			t.Errorf("file %q status = %q, want %q", f.Path, f.Status, want[f.Path])
		}
		if f.Path == "README.md" && f.Additions != 1 {
			t.Errorf("README additions = %d, want 1", f.Additions)
		}
		if f.Path == "new.txt" && f.Additions != 2 {
			t.Errorf("new.txt additions = %d, want 2", f.Additions)
		}
	}
}

func TestStatusCleanAfterCommit(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "README.md", "one\n")
	commitAll(t, dir, "initial")

	st := runner().Status(context.Background(), dir)
	if !st.Available || len(st.Files) != 0 {
		t.Fatalf("Status = %+v, want a clean repository", st)
	}
	if st.Additions != 0 || st.Deletions != 0 {
		t.Fatalf("diffstat = +%d -%d, want +0 -0", st.Additions, st.Deletions)
	}
}

func TestUnicodePathStatus(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "初始.txt", "x\n")
	commitAll(t, dir, "初始")
	writeFile(t, dir, "初始.txt", "x\ny\n")

	st := runner().Status(context.Background(), dir)
	if len(st.Files) != 1 || st.Files[0].Path != "初始.txt" {
		t.Fatalf("files = %+v, want 初始.txt", st.Files)
	}
}

func TestDiffTrackedAndUntracked(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "app.txt", "old\n")
	commitAll(t, dir, "initial")
	writeFile(t, dir, "app.txt", "new\n")
	writeFile(t, dir, "fresh.txt", "hello\n")

	r := runner()
	tracked, err := r.Diff(context.Background(), dir, "app.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !tracked.Available || !strings.Contains(tracked.Patch, "-old") || !strings.Contains(tracked.Patch, "+new") {
		t.Fatalf("tracked diff = %+v", tracked)
	}
	if tracked.Status != "M" {
		t.Fatalf("tracked status = %q, want M", tracked.Status)
	}

	fresh, err := r.Diff(context.Background(), dir, "fresh.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !fresh.Available || !strings.Contains(fresh.Patch, "+hello") {
			t.Fatalf("untracked diff = %+v", fresh)
	}
	if fresh.Status != "U" {
		t.Fatalf("untracked status = %q, want U", fresh.Status)
	}
}

func TestLogAcrossBranchesAndLimit(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "a.txt", "1\n")
	commitAll(t, dir, "one")
	runGit(t, dir, "checkout", "-q", "-b", "feat/x")
	writeFile(t, dir, "b.txt", "2\n")
	commitAll(t, dir, "two")
	runGit(t, dir, "checkout", "-q", "main")
	writeFile(t, dir, "c.txt", "3\n")
	commitAll(t, dir, "three")

	r := runner()
	log := r.Log(context.Background(), dir, 10)
	if !log.Available || len(log.Commits) != 3 {
		t.Fatalf("log = %+v, want 3 commits", log)
	}
	var hasMain, hasFeature bool
	for _, c := range log.Commits {
		if c.Short == "" || len(c.Short) > 7 {
			t.Errorf("short hash = %q", c.Short)
		}
		for _, ref := range c.Refs {
			if ref == "refs/heads/main" {
				hasMain = true
			}
			if ref == "refs/heads/feat/x" {
				hasFeature = true
			}
		}
	}
	if !hasMain || !hasFeature {
		t.Fatalf("refs missing: main=%v feature=%v log=%+v", hasMain, hasFeature, log.Commits)
	}

	page := r.Log(context.Background(), dir, 1)
	if !page.Available || len(page.Commits) != 1 || !page.HasMore {
		t.Fatalf("limited log = %+v, want 1 commit and hasMore", page)
	}
	if page.Commits[0].Hash == "" {
		t.Fatal("limited log lost the hash")
	}
}

func TestLogMergeParents(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "base.txt", "base\n")
	commitAll(t, dir, "base")
	runGit(t, dir, "checkout", "-q", "-b", "topic")
	writeFile(t, dir, "topic.txt", "topic\n")
	commitAll(t, dir, "topic")
	runGit(t, dir, "checkout", "-q", "main")
	writeFile(t, dir, "main.txt", "main\n")
	commitAll(t, dir, "main")
	runGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"merge", "-q", "--no-ff", "-m", "merge topic", "topic")

	log := runner().Log(context.Background(), dir, 10)
	var merge *cmsgit.Commit
	for i := range log.Commits {
		if len(log.Commits[i].Parents) == 2 {
			merge = &log.Commits[i]
		}
	}
	if merge == nil {
		t.Fatalf("no merge commit in %+v", log.Commits)
	}
	if merge.Subject != "merge topic" {
		t.Fatalf("merge subject = %q", merge.Subject)
	}
}

func TestFilesExcludeIgnored(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, ".gitignore", "ignored.txt\n")
	writeFile(t, dir, "keep.txt", "k\n")
	writeFile(t, dir, "ignored.txt", "no\n")
	commitAll(t, dir, "initial")
	writeFile(t, dir, "new.txt", "n\n")

	files := runner().Files(context.Background(), dir)
	if !files.Available {
		t.Fatalf("Files unavailable: %s", files.Reason)
	}
	got := map[string]bool{}
	for _, f := range files.Files {
		got[f] = true
	}
	if !got["keep.txt"] || !got["new.txt"] || got["ignored.txt"] {
		t.Fatalf("files = %v", files.Files)
	}
}

func TestReadFileAndPathSafety(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "src/app.txt", "hello\nworld\n")
	commitAll(t, dir, "initial")

	r := runner()
	f, err := r.ReadFile(context.Background(), dir, "src/app.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Available || f.Content != "hello\nworld\n" || f.Binary || f.Truncated {
		t.Fatalf("file = %+v", f)
	}
	if f.Size != int64(len(f.Content)) {
		t.Fatalf("size = %d, content = %d bytes", f.Size, len(f.Content))
	}

	for _, bad := range []string{"../etc/passwd", "/etc/passwd", "src/../../etc/passwd", ""} {
		if _, err := r.ReadFile(context.Background(), dir, bad); err == nil {
			t.Fatalf("ReadFile(%q) succeeded, want an error", bad)
		}
	}

	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "leak.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := r.ReadFile(context.Background(), dir, "leak.txt"); err == nil {
		t.Fatal("ReadFile followed a symlink out of the repository")
	}
}

func TestReadFileBinary(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "blob.bin", "\x00\x01\x02")
	commitAll(t, dir, "initial")

	f, err := runner().ReadFile(context.Background(), dir, "blob.bin")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Available || !f.Binary || f.Content != "" {
		t.Fatalf("binary file = %+v", f)
	}
}

func TestNotRepository(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "file.txt", "x\n")

	ctx := context.Background()
	st := runner().Status(ctx, dir)
	if st.Available || !strings.Contains(st.Reason, "不是 Git 仓库") {
		t.Fatalf("Status = %+v, want unavailable", st)
	}
	log := runner().Log(ctx, dir, 10)
	if log.Available || !strings.Contains(log.Reason, "不是 Git 仓库") {
		t.Fatalf("Log = %+v, want unavailable", log)
	}
	files := runner().Files(ctx, dir)
	if files.Available || !strings.Contains(files.Reason, "不是 Git 仓库") {
		t.Fatalf("Files = %+v, want unavailable", files)
	}
}

func TestEmptyRepository(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "new.txt", "a\nb\n")

	ctx := context.Background()
	st := runner().Status(ctx, dir)
	if !st.Available {
		t.Fatalf("Status unavailable: %s", st.Reason)
	}
	if len(st.Files) != 1 || st.Files[0].Status != "U" || st.Files[0].Additions != 2 {
		t.Fatalf("files = %+v", st.Files)
	}
	log := runner().Log(ctx, dir, 10)
	if !log.Available || len(log.Commits) != 0 {
		t.Fatalf("Log = %+v, want an empty available graph", log)
	}
	d, err := runner().Diff(ctx, dir, "new.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Available || !strings.Contains(d.Patch, "+a") {
		t.Fatalf("untracked diff = %+v", d)
	}
}

func TestDiffStagedFileInUnbornRepository(t *testing.T) {
	dir := newRepo(t)
	writeFile(t, dir, "first.txt", "hello\n")
	runGit(t, dir, "add", "-A")

	d, err := runner().Diff(context.Background(), dir, "first.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Available || !strings.Contains(d.Patch, "+hello") {
		t.Fatalf("diff = %+v, want the added file as a new-file patch", d)
	}
}
