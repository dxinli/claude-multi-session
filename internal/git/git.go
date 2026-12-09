// Package git provides the read-only queries behind the workspace Git panels:
// status, per-file diff, commit graph, tracked file list and file contents.
//
// It never stages, commits, checks out, resets or pushes. Every command runs in
// the Session's Working Directory with a timeout and an output cap, and every
// path that reaches the filesystem is resolved under the repository root.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultTimeout bounds one git command. A hung network filesystem must not
	// hold an HTTP request open indefinitely.
	defaultTimeout = 10 * time.Second

	maxStatusBytes   = 4 << 20
	maxNumstatBytes  = 4 << 20
	maxLogBytes      = 8 << 20
	maxFilesBytes    = 8 << 20
	maxDiffBytes     = 512 << 10
	maxFileBytes     = 512 << 10
	maxUntrackedRead = 2 << 20
	maxFileList      = 5000
	maxStderrBytes   = 16 << 10

	// DefaultLogLimit is the page size used when the caller does not ask.
	DefaultLogLimit = 200
	// MaxLogLimit is the largest page a caller may request.
	MaxLogLimit = 500
)

// ErrInvalidPath means a requested path is absolute, escapes the repository
// root, or resolves outside it through a symlink.
var ErrInvalidPath = errors.New("非法的文件路径")

// ErrNotGitRepository is returned by the functions that need a repository when
// dir is not inside one. Status, Log and Files report it as Available=false
// instead, because "not a repository" is a normal panel state.
var ErrNotGitRepository = errors.New("不是 Git 仓库")

// Runner executes git for one query. The zero value is usable.
type Runner struct {
	// Git is the executable; empty means "git".
	Git string
	// Timeout bounds each command; zero means 10 seconds.
	Timeout time.Duration
}

// FileStatus is one changed path in the working tree.
type FileStatus struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Staged    bool   `json:"staged,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

// Status is the working tree summary for a Session's repository.
type Status struct {
	Available bool         `json:"available"`
	Reason    string       `json:"reason,omitempty"`
	RepoRoot  string       `json:"repoRoot,omitempty"`
	Branch    string       `json:"branch,omitempty"`
	Detached  bool         `json:"detached,omitempty"`
	Head      string       `json:"head,omitempty"`
	Ahead     int          `json:"ahead"`
	Behind    int          `json:"behind"`
	Additions int          `json:"additions"`
	Deletions int          `json:"deletions"`
	Files     []FileStatus `json:"files"`
	Truncated bool         `json:"truncated,omitempty"`
}

// Commit is one row of the commit graph.
type Commit struct {
	Hash    string   `json:"hash"`
	Short   string   `json:"short"`
	Parents []string `json:"parents"`
	Refs    []string `json:"refs"`
	Author  string   `json:"author"`
	Subject string   `json:"subject"`
	Time    int64    `json:"time"`
}

// Log is a page of the commit graph.
type Log struct {
	Available bool     `json:"available"`
	Reason    string   `json:"reason,omitempty"`
	Commits   []Commit `json:"commits"`
	HasMore   bool     `json:"hasMore"`
}

// Files is the tracked plus untracked file list (ignored files excluded).
type Files struct {
	Available bool     `json:"available"`
	Reason    string   `json:"reason,omitempty"`
	Files     []string `json:"files"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Diff is one file's working-tree diff against HEAD (or against /dev/null for
// an untracked file).
type Diff struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Path      string `json:"path"`
	Status    string `json:"status,omitempty"`
	Patch     string `json:"patch"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// File is the content of one working-tree file.
type File struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	Path      string `json:"path"`
	Content   string `json:"content"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Size      int64  `json:"size"`
}

func (r *Runner) gitPath() string {
	if r.Git != "" {
		return r.Git
	}
	return "git"
}

func (r *Runner) timeout() time.Duration {
	if r.Timeout > 0 {
		return r.Timeout
	}
	return defaultTimeout
}

// exec runs one git command. stdout is capped at limit bytes; a larger output
// sets truncated and the bytes past the cap are discarded. stderr is capped too
// so a hostile repository cannot flood the page.
func (r *Runner) exec(ctx context.Context, dir string, limit int, args ...string) (out []byte, stderr string, truncated bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout())
	defer cancel()

	full := append([]string{"--no-optional-locks", "-c", "core.quotepath=false"}, args...)
	cmd := exec.CommandContext(ctx, r.gitPath(), full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_OPTIONAL_LOCKS=0",
		"GIT_PAGER=cat",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	stdout := &limitWriter{limit: limit}
	stderrBuf := &limitWriter{limit: maxStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderrBuf
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("git %s 超时", firstArg(args))
	}
	return stdout.buf.Bytes(), stderrBuf.buf.String(), stdout.truncated || stderrBuf.truncated, err
}

func firstArg(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return "命令"
}

type limitWriter struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *limitWriter) Write(p []byte) (int, error) {
	n := len(p)
	if w.limit <= 0 {
		return n, nil
	}
	remain := w.limit - w.buf.Len()
	if remain <= 0 {
		w.truncated = true
		return n, nil
	}
	if len(p) > remain {
		w.buf.Write(p[:remain])
		w.truncated = true
		return n, nil
	}
	w.buf.Write(p)
	return n, nil
}

// repoRoot resolves dir to the repository root. A non-repository is reported as
// ErrNotGitRepository; a missing git executable or a broken directory is a
// different error.
func (r *Runner) repoRoot(ctx context.Context, dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", ErrNotGitRepository
	}
	out, stderr, _, err := r.exec(ctx, dir, 64<<10, "rev-parse", "--show-toplevel")
	if err != nil {
		msg := strings.ToLower(stderr)
		if strings.Contains(msg, "not a git repository") || strings.Contains(msg, "not a repository") {
			return "", ErrNotGitRepository
		}
		if errors.Is(err, exec.ErrNotFound) {
			return "", fmt.Errorf("找不到 git 可执行文件")
		}
		return "", fmt.Errorf("读取 Git 仓库失败: %s", strings.TrimSpace(stderr))
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", ErrNotGitRepository
	}
	return root, nil
}

// Status reads the branch, ahead/behind, changed files and per-file line stats.
func (r *Runner) Status(ctx context.Context, dir string) Status {
	st := Status{Files: []FileStatus{}}
	root, err := r.repoRoot(ctx, dir)
	if err != nil {
		st.Reason = err.Error()
		return st
	}
	st.Available = true
	st.RepoRoot = root

	out, stderr, truncated, err := r.exec(ctx, root, maxStatusBytes,
		"status", "--porcelain=v2", "--branch", "--untracked-files=all", "-z")
	if err != nil {
		st.Available = false
		st.Reason = "读取 Git 状态失败: " + strings.TrimSpace(stderr)
		return st
	}
	st.Truncated = truncated
	st.Files = parseStatus(out, &st)

	// `git diff HEAD` includes staged and unstaged changes to tracked files.
	// An unborn HEAD has nothing to diff against; the files are counted below
	// like untracked files.
	if st.Head != "" {
		numOut, _, numTruncated, numErr := r.exec(ctx, root, maxNumstatBytes,
			"diff", "HEAD", "--numstat", "--no-renames", "-z", "--")
		if numErr == nil {
			stats := parseNumstat(numOut)
			for i := range st.Files {
				f := &st.Files[i]
				if s, ok := stats[f.Path]; ok {
					f.Additions, f.Deletions, f.Binary = s.add, s.del, s.binary
				}
			}
			st.Truncated = st.Truncated || numTruncated
		}
	}

	for i := range st.Files {
		f := &st.Files[i]
		if f.Status == "U" && !f.Binary {
			f.Additions = countUntrackedLines(filepath.Join(root, filepath.FromSlash(f.Path)))
		}
		st.Additions += f.Additions
		st.Deletions += f.Deletions
	}
	sort.Slice(st.Files, func(i, j int) bool { return st.Files[i].Path < st.Files[j].Path })
	return st
}

// parseStatus parses `git status --porcelain=v2 -z`. Branch headers also fill
// st.Branch, st.Head, st.Ahead and st.Behind.
func parseStatus(out []byte, st *Status) []FileStatus {
	records := bytes.Split(out, []byte{0})
	files := make([]FileStatus, 0, len(records))
	for i := 0; i < len(records); i++ {
		rec := string(records[i])
		if rec == "" {
			continue
		}
		switch {
		case strings.HasPrefix(rec, "# branch.oid "):
			oid := strings.TrimPrefix(rec, "# branch.oid ")
			if oid != "(initial)" {
				st.Head = oid
			}
		case strings.HasPrefix(rec, "# branch.head "):
			head := strings.TrimPrefix(rec, "# branch.head ")
			if head == "(detached)" {
				st.Detached = true
				st.Branch = "detached"
			} else {
				st.Branch = head
			}
		case strings.HasPrefix(rec, "# branch.ab "):
			fields := strings.Fields(strings.TrimPrefix(rec, "# branch.ab "))
			for _, f := range fields {
				if len(f) < 2 {
					continue
				}
				n, _ := strconv.Atoi(f[1:])
				switch f[0] {
				case '+':
					st.Ahead = n
				case '-':
					st.Behind = n
				}
			}
		case strings.HasPrefix(rec, "1 "):
			// 1 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <path>
			fields := strings.SplitN(rec, " ", 9)
			if len(fields) < 9 {
				continue
			}
			files = append(files, newFileStatus(fields[1], fields[8], false, false))
		case strings.HasPrefix(rec, "2 "):
			// 2 <XY> <sub> <mH> <mI> <mW> <hH> <hI> <X><score> <path>\0<origPath>
			fields := strings.SplitN(rec, " ", 10)
			if len(fields) < 10 {
				continue
			}
			files = append(files, newFileStatus(fields[1], fields[9], false, false))
			if i+1 < len(records) && len(records[i+1]) > 0 {
				i++ // consume origPath
			}
		case strings.HasPrefix(rec, "u "):
			// u <XY> <sub> <m1> <m2> <m3> <mW> <h1> <h2> <h3> <path>
			fields := strings.SplitN(rec, " ", 11)
			if len(fields) < 11 {
				continue
			}
			files = append(files, newFileStatus(fields[1], fields[10], false, true))
		case strings.HasPrefix(rec, "? "):
			files = append(files, newFileStatus("??", strings.TrimPrefix(rec, "? "), true, false))
		case strings.HasPrefix(rec, "! "):
			// Ignored entries are not requested without --ignored; ignore them
			// if a future version starts reporting them.
		}
	}
	return files
}

func newFileStatus(xy, path string, untracked, unmerged bool) FileStatus {
	return FileStatus{
		Path:   path,
		Status: statusLetter(xy, untracked, unmerged),
		Staged: !untracked && len(xy) > 0 && xy[0] != '.' && xy[0] != ' ' && xy[0] != '?',
	}
}

func statusLetter(xy string, untracked, unmerged bool) string {
	if untracked {
		return "U"
	}
	if unmerged {
		return "C"
	}
	if len(xy) < 2 {
		return "M"
	}
	x, y := xy[0], xy[1]
	switch {
	case x == 'R' || y == 'R':
		return "R"
	case x == 'C' || y == 'C':
		return "C"
	case x == 'A':
		return "A"
	case x == 'D' || y == 'D':
		return "D"
	case x == 'U' || y == 'U':
		return "C"
	default:
		return "M"
	}
}

type numstat struct {
	add, del int
	binary   bool
}

func parseNumstat(out []byte) map[string]numstat {
	stats := make(map[string]numstat)
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		parts := bytes.SplitN(rec, []byte{'\t'}, 3)
		if len(parts) < 3 {
			continue
		}
		path := string(parts[2])
		if path == "" {
			continue
		}
		s := numstat{}
		if string(parts[0]) == "-" || string(parts[1]) == "-" {
			s.binary = true
		} else {
			s.add, _ = strconv.Atoi(string(parts[0]))
			s.del, _ = strconv.Atoi(string(parts[1]))
		}
		stats[path] = s
	}
	return stats
}

// countUntrackedLines counts the lines of an untracked file so the changes list
// has a plausible +N. A binary or oversized file reports zero rather than a
// misleading count.
func countUntrackedLines(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, maxUntrackedRead)
	n, _ := f.Read(buf)
	if n == 0 {
		return 0
	}
	data := buf[:n]
	if bytes.IndexByte(data, 0) >= 0 {
		return 0
	}
	lines := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		lines++
	}
	if int64(n) == int64(maxUntrackedRead) {
		// The file may continue; the count is a lower bound, so avoid
		// pretending it is exact.
		return 0
	}
	return lines
}

// Diff renders one file's working-tree diff. Tracked files are diffed against
// HEAD; untracked files against /dev/null.
func (r *Runner) Diff(ctx context.Context, dir, path string) (Diff, error) {
	d := Diff{}
	root, err := r.repoRoot(ctx, dir)
	if err != nil {
		d.Reason = err.Error()
		return d, err
	}
	if err := checkPath(root, path); err != nil {
		return d, err
	}
	d.Available = true
	d.Path = path

	st := r.Status(ctx, dir)
	for _, f := range st.Files {
		if f.Path == path {
			d.Status = f.Status
			break
		}
	}

	tracked := false
	if _, _, _, err := r.exec(ctx, root, 64<<10, "ls-files", "--error-unmatch", "--", path); err == nil {
		tracked = true
	}
	// An unborn HEAD has no tree to diff against, so even an added file is
	// rendered as a new file.
	hasHead := false
	if _, _, _, err := r.exec(ctx, root, 64<<10, "rev-parse", "--verify", "HEAD"); err == nil {
		hasHead = true
	}

	var out []byte
	var stderr string
	var truncated bool
	if tracked && hasHead {
		out, stderr, truncated, err = r.exec(ctx, root, maxDiffBytes,
			"diff", "HEAD", "--no-color", "--no-ext-diff", "--no-renames", "--", path)
		if err != nil && !isDiffExit(err) {
			d.Available = false
			d.Reason = "读取 diff 失败: " + strings.TrimSpace(stderr)
			return d, nil
		}
	} else {
		// Untracked (or no HEAD): `git diff --no-index` exits 1 when files
		// differ, which is the normal case here.
		out, stderr, truncated, err = r.exec(ctx, root, maxDiffBytes,
			"diff", "--no-index", "--no-color", "--", os.DevNull, path)
		if err != nil && !isDiffExit(err) {
			d.Available = false
			d.Reason = "读取 diff 失败: " + strings.TrimSpace(stderr)
			return d, nil
		}
	}
	d.Truncated = truncated
	d.Patch = string(out)
	if strings.Contains(d.Patch, "Binary files ") || strings.Contains(d.Patch, "GIT binary patch") {
		d.Binary = true
	}
	return d, nil
}

// isDiffExit reports the exit status 1 that `git diff` uses for "differences
// found". The runner only exposes a wrapped error, so match the message shape
// and the ExitError type.
func isDiffExit(err error) bool {
	var exitErr *exec.ExitError
	return errors.As(err, &exitErr) && exitErr.ExitCode() == 1
}

// Log returns one page of the commit graph, newest first, across all refs.
// Parent hashes let the page lay out merge lanes.
func (r *Runner) Log(ctx context.Context, dir string, limit int) Log {
	l := Log{Commits: []Commit{}}
	root, err := r.repoRoot(ctx, dir)
	if err != nil {
		l.Reason = err.Error()
		return l
	}
	l.Available = true
	if limit <= 0 {
		limit = DefaultLogLimit
	}
	if limit > MaxLogLimit {
		limit = MaxLogLimit
	}

	out, stderr, _, err := r.exec(ctx, root, maxLogBytes,
		"log", "--all", "--topo-order", "--decorate=full", "--no-color",
		"--format=%H%x00%P%x00%an%x00%at%x00%D%x00%s", "-n", strconv.Itoa(limit+1))
	if err != nil {
		// An empty repository has no HEAD to log; that is an empty graph, not
		// an error. Any other failure is reported in the panel.
		if _, _, _, verr := r.exec(ctx, root, 64<<10, "rev-parse", "--verify", "HEAD"); verr != nil {
			return l
		}
		l.Available = false
		l.Reason = "读取提交图失败: " + strings.TrimSpace(stderr)
		return l
	}

	lines := bytes.Split(bytes.TrimSpace(out), []byte{'\n'})
	for _, line := range lines {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		fields := bytes.SplitN(line, []byte{0}, 6)
		if len(fields) < 6 {
			continue
		}
		hash := string(fields[0])
		t, _ := strconv.ParseInt(string(fields[3]), 10, 64)
		l.Commits = append(l.Commits, Commit{
			Hash:    hash,
			Short:   shortHash(hash),
			Parents: splitFields(fields[1]),
			Refs:    parseDecorations(string(fields[4])),
			Author:  string(fields[2]),
			Subject: string(fields[5]),
			Time:    t,
		})
	}
	if len(l.Commits) > limit {
		l.Commits = l.Commits[:limit]
		l.HasMore = true
	}
	return l
}

func shortHash(hash string) string {
	if len(hash) > 7 {
		return hash[:7]
	}
	return hash
}

func splitFields(b []byte) []string {
	s := strings.TrimSpace(string(b))
	if s == "" {
		return []string{}
	}
	return strings.Fields(s)
}

// parseDecorations turns the full `%D` decoration into ref names. With
// --decorate=full local and remote branches are unambiguous; the client colors
// refs/heads green, refs/remotes purple and refs/tags neutral.
func parseDecorations(deco string) []string {
	deco = strings.TrimSpace(deco)
	if deco == "" {
		return []string{}
	}
	refs := make([]string, 0, 4)
	for _, part := range strings.Split(deco, ",") {
		part = strings.TrimSpace(part)
		switch {
		case part == "":
			continue
		case part == "HEAD":
			refs = append(refs, "HEAD")
		case strings.HasPrefix(part, "HEAD -> "):
			refs = append(refs, "HEAD")
			refs = appendUnique(refs, strings.TrimPrefix(part, "HEAD -> "))
		case strings.HasPrefix(part, "tag: "):
			refs = appendUnique(refs, strings.TrimPrefix(part, "tag: "))
		default:
			refs = appendUnique(refs, part)
		}
	}
	return refs
}

func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}

// Files lists tracked and untracked (not ignored) paths under the repository
// root. Large repositories are capped; the client shows a notice.
func (r *Runner) Files(ctx context.Context, dir string) Files {
	f := Files{Files: []string{}}
	root, err := r.repoRoot(ctx, dir)
	if err != nil {
		f.Reason = err.Error()
		return f
	}
	f.Available = true

	out, stderr, truncated, err := r.exec(ctx, root, maxFilesBytes,
		"ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		f.Available = false
		f.Reason = "读取文件列表失败: " + strings.TrimSpace(stderr)
		return f
	}
	seen := make(map[string]bool, 256)
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		path := string(rec)
		if seen[path] {
			continue
		}
		seen[path] = true
		f.Files = append(f.Files, path)
		if len(f.Files) >= maxFileList {
			f.Truncated = true
			break
		}
	}
	f.Truncated = f.Truncated || truncated
	sort.Strings(f.Files)
	return f
}

// ReadFile returns the working-tree content of one file. Binary files and files
// over the cap return metadata without content.
func (r *Runner) ReadFile(ctx context.Context, dir, path string) (File, error) {
	f := File{Path: path}
	root, err := r.repoRoot(ctx, dir)
	if err != nil {
		return f, err
	}
	full, err := resolvePath(root, path)
	if err != nil {
		return f, err
	}
	st, err := os.Stat(full)
	if err != nil {
		return f, fmt.Errorf("读取文件失败: %w", err)
	}
	if !st.Mode().IsRegular() {
		return f, fmt.Errorf("不是普通文件")
	}
	f.Available = true
	f.Size = st.Size()

	in, err := os.Open(full)
	if err != nil {
		return f, fmt.Errorf("读取文件失败: %w", err)
	}
	defer in.Close()
	buf := make([]byte, maxFileBytes+1)
	n, _ := in.Read(buf)
	data := buf[:n]
	if bytes.IndexByte(data, 0) >= 0 {
		f.Binary = true
		return f, nil
	}
	if len(data) > maxFileBytes {
		data = data[:maxFileBytes]
		f.Truncated = true
	}
	f.Content = string(data)
	return f, nil
}

// checkPath reports whether a repository-relative path is safe to hand to git.
// It cannot catch a symlink; ReadFile does that after resolving the path.
func checkPath(root, path string) error {
	if path == "" || strings.ContainsRune(path, 0) {
		return ErrInvalidPath
	}
	clean := filepath.Clean(filepath.FromSlash(path))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return ErrInvalidPath
	}
	full := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ErrInvalidPath
	}
	return nil
}

// resolvePath checks a path and then resolves symlinks, requiring the final file
// to stay under the (also resolved) repository root.
func resolvePath(root, path string) (string, error) {
	if err := checkPath(root, path); err != nil {
		return "", err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		realRoot = root
	}
	full := filepath.Join(root, filepath.Clean(filepath.FromSlash(path)))
	realFull, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(realRoot, realFull)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	return realFull, nil
}
