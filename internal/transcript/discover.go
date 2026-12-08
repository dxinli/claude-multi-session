package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// maxHeadScanBytes bounds how much of a transcript discovery reads while
	// looking for the first cwd event. The first cwd normally appears within the
	// first few lines; the cap keeps a corrupt or unusual file from making a
	// rescan expensive.
	maxHeadScanBytes = 512 * 1024
	// maxTailMetaBytes bounds the tail read used to find a display title.
	maxTailMetaBytes = 64 * 1024
)

// ObservedFile is one external Claude Code transcript found under projectsDir.
// It is the data-discovery half of an Observed Session; Session policy (managed
// exclusion, active state, display name fallback) belongs to internal/session.
type ObservedFile struct {
	// SessionID is the Claude Session ID, taken from the transcript file name.
	SessionID string
	// Cwd is the first cwd found in the transcript body. It is empty when the
	// transcript has no cwd event yet.
	Cwd string
	// Name is the newest ai-title (or agent-name) in the transcript, when one is
	// available.
	Name string
	// Slug is the encoded project directory name. It identifies the project
	// bucket but must never be decoded back into a cwd.
	Slug string
	// Path is the transcript file.
	Path string
	// UpdatedAt is the file modification time, which is a cheap proxy for
	// activity; it is not a realtime signal.
	UpdatedAt time.Time
	// Size is the file size in bytes.
	Size int64
}

type discoveryEnvelope struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	CWD       string `json:"cwd"`
	AITitle   string `json:"aiTitle"`
	AgentName string `json:"agentName"`
}

// Scan finds main Claude Code transcripts under projectsDir. It reads only
// top-level *.jsonl files, so subagent transcripts under
// <sessionId>/subagents/ are excluded. When the same Claude Session ID appears
// in more than one project directory (a relocated transcript), the newest file
// wins.
//
// A missing projectsDir is an empty result, not an error. Individual unreadable
// files are skipped; only a failure to read projectsDir itself is returned.
func Scan(projectsDir string) ([]ObservedFile, error) {
	return ScanWithPrevious(projectsDir, nil)
}

// ScanWithPrevious is Scan with a per-file metadata cache. When an entry in
// previous has the same absolute path, modification time and size, its Cwd and
// Name are reused instead of re-reading the transcript head and tail. An
// unchanged-file sweep therefore only stats each file, which keeps continuous
// refresh cheap on a large corpus.
func ScanWithPrevious(projectsDir string, previous []ObservedFile) ([]ObservedFile, error) {
	if projectsDir == "" {
		projectsDir = DefaultProjectsDir()
	}
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	cached := make(map[string]ObservedFile, len(previous))
	for _, f := range previous {
		if f.Path != "" {
			cached[f.Path] = f
		}
	}

	byID := make(map[string]ObservedFile)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		projectDir := filepath.Join(projectsDir, entry.Name())
		files, err := os.ReadDir(projectDir)
		if err != nil {
			continue
		}
		for _, f := range files {
			if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
				continue
			}
			sessionID := strings.TrimSuffix(f.Name(), ".jsonl")
			if sessionID == "" || strings.HasPrefix(sessionID, "agent-") {
				continue
			}
			path := filepath.Join(projectDir, f.Name())
			if abs, err := filepath.Abs(path); err == nil {
				path = abs
			}
			st, err := os.Stat(path)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			info := ObservedFile{
				SessionID: sessionID,
				Slug:      entry.Name(),
				Path:      path,
				UpdatedAt: st.ModTime().UTC(),
				Size:      st.Size(),
			}
			if prev, ok := cached[path]; ok && prev.Size == info.Size &&
				prev.UpdatedAt.UnixNano() == info.UpdatedAt.UnixNano() {
				// Unchanged file: reuse parsed metadata instead of re-reading.
				info.Cwd = prev.Cwd
				info.Name = prev.Name
			} else {
				info.Cwd = readFirstCwd(path)
				info.Name = readDisplayName(path, st.Size())
			}

			if prev, ok := byID[sessionID]; ok && !info.UpdatedAt.After(prev.UpdatedAt) {
				continue
			}
			byID[sessionID] = info
		}
	}

	out := make([]ObservedFile, 0, len(byID))
	for _, info := range byID {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	return out, nil
}

// readFirstCwd scans the beginning of a transcript for the first cwd field.
// This is deliberately forward-only: the task needs the working directory to
// resume in, and the earliest cwd is what Claude Code started with. A missing
// cwd is tolerated and returned as "".
func readFirstCwd(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	br := bufio.NewReaderSize(f, 64*1024)
	var read int64
	for read < maxHeadScanBytes {
		line, err := br.ReadBytes('\n')
		read += int64(len(line))
		line = trimNUL(line)
		var env discoveryEnvelope
		if len(line) > 0 && json.Unmarshal(line, &env) == nil && env.CWD != "" {
			return env.CWD
		}
		if err != nil {
			break
		}
	}
	return ""
}

// readDisplayName returns the newest ai-title in the tail of the file, falling
// back to an agent name. The tail is enough because titles are written as the
// conversation evolves; reading the whole transcript (up to 20 MB) on every
// refresh would be wasteful.
func readDisplayName(path string, size int64) string {
	if size <= 0 {
		return ""
	}
	n := size
	if n > maxTailMetaBytes {
		n = maxTailMetaBytes
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, err := f.Seek(size-n, io.SeekStart); err != nil {
		return ""
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}

	lines := bytes.Split(data, []byte("\n"))
	if n < size && len(lines) > 0 {
		// The first line can be cut mid-object; it cannot be parsed.
		lines = lines[1:]
	}
	var title, agent string
	for _, line := range lines {
		line = trimNUL(line)
		var env discoveryEnvelope
		if len(line) == 0 || json.Unmarshal(line, &env) != nil {
			continue
		}
		if env.AITitle != "" {
			title = env.AITitle
		}
		if env.AgentName != "" {
			agent = env.AgentName
		}
	}
	if title != "" {
		return title
	}
	return agent
}

func trimNUL(line []byte) []byte {
	if i := bytes.IndexByte(line, 0); i >= 0 {
		line = line[:i]
	}
	return bytes.TrimSpace(line)
}
