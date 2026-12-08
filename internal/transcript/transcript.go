// Package transcript reads Claude Code JSONL transcripts and turns them into a
// render-ready Timeline view model.
//
// A transcript is append-only and not linear: it can contain abandoned rewinds,
// meta events and parallel tool results that are siblings rather than ancestors.
// Read renders only the branch reachable from the newest event, and pairs each
// tool result with its tool_use so the page never shows raw result events.
package transcript

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	// DefaultLimit is the page size when the caller does not ask for one.
	DefaultLimit = 100
	// MaxLimit is the largest page a caller may request.
	MaxLimit = 500

	// MaxResultBytes caps one tool result shown in a Tool Card. Larger output
	// is truncated at a UTF-8 boundary and the item is flagged Truncated.
	MaxResultBytes = 32 * 1024
	// MaxDiffLines caps the unified diff attached to an Edit/Write card.
	MaxDiffLines = 2000
	// MaxInputBytes caps a tool_use input object. Individual strings inside it
	// are shortened first; if the object is still too large it becomes a
	// placeholder, so a Write of a huge file cannot bloat the response.
	MaxInputBytes = 64 * 1024
	// maxInputStringBytes is the per-string cap applied while shrinking input.
	maxInputStringBytes = 16 * 1024
)

// ErrNotFound means no transcript file exists for the Claude Session ID.
var ErrNotFound = errors.New("找不到会话的 Transcript")

// Timeline is the page's view of one Session's conversation. Items are ordered
// oldest to newest. Before is the byte offset of the first line of this page,
// and is the cursor for the next older page; HasMore says whether one exists.
type Timeline struct {
	SessionID   string    `json:"sessionId"`
	Cwd         string    `json:"cwd"`
	Items       []Item    `json:"items"`
	HasMore     bool      `json:"hasMore"`
	Before      int64     `json:"before"`
	UpdatedAt   time.Time `json:"updatedAt"`
	Unavailable bool      `json:"unavailable,omitempty"`
	Reason      string    `json:"reason,omitempty"`
}

// Item is one renderable Timeline entry.
type Item struct {
	// ID is the tool_use id for a tool card, empty otherwise.
	ID string `json:"id,omitempty"`
	// Kind is message, thinking, tool or notice.
	Kind string `json:"kind"`
	// Role is user or assistant for a message.
	Role string `json:"role,omitempty"`
	// Text is markdown for messages and thinking, and plain text for notices.
	Text string `json:"text,omitempty"`

	Name   string          `json:"name,omitempty"`
	Input  json.RawMessage `json:"input,omitempty"`
	Result string          `json:"result,omitempty"`
	Status string          `json:"status,omitempty"`

	Permission *Permission `json:"permission,omitempty"`
	Diff       *Diff       `json:"diff,omitempty"`
	Todos      []Todo      `json:"todos,omitempty"`
	Agent      *Agent      `json:"agent,omitempty"`
	Plan       string      `json:"plan,omitempty"`

	// Level is info or error for a notice.
	Level string `json:"level,omitempty"`
	// Truncated marks a result, diff or input shortened to fit the payload cap.
	Truncated bool `json:"truncated,omitempty"`
	// Offset is the byte offset of the source line; it is the pagination key.
	Offset int64 `json:"offset"`
	// Timestamp is the event timestamp when the transcript has one.
	Timestamp string `json:"timestamp,omitempty"`
}

// Permission is the decision attached to a tool result event.
type Permission struct {
	Decision   string `json:"decision"`
	Source     string `json:"source,omitempty"`
	ReasonType string `json:"reasonType,omitempty"`
	ReasonCode string `json:"reasonCode,omitempty"`
	GrantScope string `json:"grantScope,omitempty"`
}

// Diff is a unified diff built from a tool result's structuredPatch.
type Diff struct {
	FilePath  string `json:"filePath,omitempty"`
	Hunks     []Hunk `json:"hunks"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Hunk is one structuredPatch hunk.
type Hunk struct {
	OldStart int      `json:"oldStart"`
	OldLines int      `json:"oldLines"`
	NewStart int      `json:"newStart"`
	NewLines int      `json:"newLines"`
	Lines    []string `json:"lines"`
}

// Todo is one TodoWrite entry.
type Todo struct {
	Content    string `json:"content"`
	Status     string `json:"status"`
	ActiveForm string `json:"activeForm,omitempty"`
}

// Agent is the metadata of an Agent/Task tool call.
type Agent struct {
	Description  string `json:"description,omitempty"`
	SubagentType string `json:"subagentType,omitempty"`
	Model        string `json:"model,omitempty"`
	AgentID      string `json:"agentId,omitempty"`
	Status       string `json:"status,omitempty"`
	Prompt       string `json:"prompt,omitempty"`
	Async        bool   `json:"async,omitempty"`
}

// Options select the transcript to read and the page to render.
type Options struct {
	ProjectsDir string
	Cwd         string
	SessionID   string
	Limit       int
	Before      int64
}

// DefaultProjectsDir returns ~/.claude/projects.
func DefaultProjectsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "projects")
}

// Build locates and reads a Session's transcript. Missing files and read
// failures become an unavailable Timeline with a reason instead of an error:
// the page shows "暂无时间线" and keeps working.
func Build(opts Options) Timeline {
	tl := Timeline{SessionID: opts.SessionID, Cwd: opts.Cwd, Items: []Item{}}
	if opts.SessionID == "" {
		tl.Unavailable = true
		tl.Reason = "该会话没有 Claude Session ID"
		return tl
	}
	path, err := Locate(opts.ProjectsDir, opts.Cwd, opts.SessionID)
	if err != nil {
		tl.Unavailable = true
		tl.Reason = err.Error()
		return tl
	}
	got, err := Read(path, opts.Limit, opts.Before)
	if err != nil {
		tl.Unavailable = true
		tl.Reason = "读取 Transcript 失败: " + err.Error()
		return tl
	}
	if got.Cwd == "" {
		got.Cwd = opts.Cwd
	}
	// The caller located the file by this Claude Session ID; report that same
	// identity even if the file has no events yet.
	got.SessionID = opts.SessionID
	return got
}

// Read parses the transcript at path and returns one page. A malformed or
// partially appended line is skipped, never fatal.
func Read(path string, limit int, before int64) (Timeline, error) {
	f, err := os.Open(path)
	if err != nil {
		return Timeline{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Timeline{}, err
	}

	events, meta := readEvents(f)
	items := renderItems(events)
	page, hasMore, next := paginate(items, normalizeLimit(limit), before)
	if page == nil {
		page = []Item{}
	}

	return Timeline{
		SessionID: meta.sessionID,
		Cwd:       meta.cwd,
		Items:     page,
		HasMore:   hasMore,
		Before:    next,
		UpdatedAt: st.ModTime().UTC(),
	}, nil
}

// Locate finds <projectsDir>/<encoded-cwd>/<sessionID>.jsonl. A transcript can
// move between project directories (worktree, /cd), so it falls back to
// searching every project directory for the same file name.
func Locate(projectsDir, cwd, sessionID string) (string, error) {
	if sessionID == "" {
		return "", errors.New("该会话没有 Claude Session ID")
	}
	if sessionID == "." || sessionID == ".." || filepath.Base(sessionID) != sessionID ||
		strings.ContainsAny(sessionID, `/\`) {
		return "", fmt.Errorf("%w: 非法的会话 ID %q", ErrNotFound, sessionID)
	}
	if projectsDir == "" {
		projectsDir = DefaultProjectsDir()
	}
	if cwd != "" {
		p := filepath.Join(projectsDir, EncodeProjectDir(cwd), sessionID+".jsonl")
		if isFile(p) {
			return p, nil
		}
	}
	entries, err := os.ReadDir(projectsDir)
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("读取 %s 失败: %w", projectsDir, err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(projectsDir, e.Name(), sessionID+".jsonl")
		if isFile(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNotFound, sessionID)
}

// EncodeProjectDir maps an absolute cwd to the project directory name Claude
// Code uses: every UTF-16 code unit outside [A-Za-z0-9] becomes '-'. Iterating
// UTF-16 matters: a non-BMP character (a surrogate pair) becomes two dashes,
// which a Go regexp or strings.Map would collapse into one.
func EncodeProjectDir(cwd string) string {
	var b strings.Builder
	b.Grow(len(cwd))
	for _, u := range utf16.Encode([]rune(cwd)) {
		if (u >= 'a' && u <= 'z') || (u >= 'A' && u <= 'Z') || (u >= '0' && u <= '9') {
			b.WriteRune(rune(u))
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

func isFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return DefaultLimit
	}
	if limit > MaxLimit {
		return MaxLimit
	}
	return limit
}

// paginate returns up to limit items ending before byte offset before (0 means
// the newest page). next is the offset of the first returned item, or 0 when
// no older item exists.
func paginate(items []Item, limit int, before int64) (page []Item, hasMore bool, next int64) {
	end := len(items)
	if before > 0 {
		end = sort.Search(len(items), func(i int) bool { return items[i].Offset >= before })
	}
	start := end - limit
	if start < 0 {
		start = 0
	}
	// One source line can emit several items with the same Offset (text,
	// thinking, tool_use). Never split a line group across pages: move the
	// boundary back to the group's first item. The page may exceed limit by a
	// few items, which is preferable to dropping them.
	for start > 0 && items[start-1].Offset == items[start].Offset {
		start--
	}
	page = items[start:end]
	hasMore = start > 0
	if hasMore && len(page) > 0 {
		next = page[0].Offset
	}
	return page, hasMore, next
}
