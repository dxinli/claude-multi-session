package session

import (
	"os"
	"regexp"
	"strconv"
	"strings"
)

// claudeSessionIDPattern matches the UUIDs claude accepts for --session-id and
// --resume. Restricting the match keeps arbitrary pane arguments from being
// mistaken for a conversation ID.
var claudeSessionIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// claudeSessionIDFromProcess recovers the Claude Session ID of an adopted
// Session from its pane's process tree. The manager starts claude with
// --session-id (or --resume) in the pane command, so after a state-directory
// loss that argument is still visible in /proc even though sessions.json is
// gone. A claude started by hand without either flag has no recoverable ID.
//
// The pane PID is the process tmux started. It may be the login shell that has
// not exec'd claude yet, or a wrapper, so the search walks children too. A
// missing /proc entry (another OS, a dead process, a permission failure) simply
// yields "".
func claudeSessionIDFromProcess(pid int) string {
	if pid <= 0 {
		return ""
	}
	seen := map[int]bool{}
	queue := []int{pid}
	for depth := 0; depth < 5 && len(queue) > 0; depth++ {
		next := make([]int, 0, len(queue))
		for _, p := range queue {
			if p <= 0 || seen[p] {
				continue
			}
			seen[p] = true
			if id := sessionIDFromCmdline(processArgv(p)); id != "" {
				return id
			}
			next = append(next, processChildren(p)...)
		}
		queue = next
	}
	return ""
}

// processArgv reads a process's argument vector. Linux exposes it NUL
// separated; macOS and BSD do not have this file, so the read fails and the
// caller treats the process as having no recoverable ID.
func processArgv(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(raw) == 0 {
		return nil
	}
	parts := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
	out := parts[:0]
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// processChildren lists a process's direct children through /proc/<pid>/task/<pid>/children.
func processChildren(pid int) []int {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/task/" + strconv.Itoa(pid) + "/children")
	if err != nil {
		return nil
	}
	fields := strings.Fields(string(raw))
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// sessionIDFromCmdline finds --session-id/--resume in an argv. It accepts both
// the separate ("--resume", id) and joined ("--resume=<id>"/"--resume=id")
// spellings claude supports, plus the -r short resume flag.
func sessionIDFromCmdline(argv []string) string {
	for i, arg := range argv {
		switch {
		case arg == "--session-id" || arg == "--resume" || arg == "-r":
			if i+1 < len(argv) && claudeSessionIDPattern.MatchString(argv[i+1]) {
				return argv[i+1]
			}
		case strings.HasPrefix(arg, "--session-id="):
			if id := strings.TrimPrefix(arg, "--session-id="); claudeSessionIDPattern.MatchString(id) {
				return id
			}
		case strings.HasPrefix(arg, "--resume="):
			if id := strings.TrimPrefix(arg, "--resume="); claudeSessionIDPattern.MatchString(id) {
				return id
			}
		}
	}
	// The manager wraps the command in `sh -lic '...'`, so the whole claude
	// invocation can arrive as one shell word. Look inside each word too.
	for _, arg := range argv {
		fields := strings.FieldsFunc(arg, func(r rune) bool {
			return r == ' ' || r == '\t' || r == '\n' || r == '\'' || r == '"'
		})
		if id := sessionIDInFields(fields); id != "" {
			return id
		}
	}
	return ""
}

func sessionIDInFields(fields []string) string {
	for i, field := range fields {
		if field != "--session-id" && field != "--resume" && field != "-r" {
			continue
		}
		if i+1 < len(fields) && claudeSessionIDPattern.MatchString(fields[i+1]) {
			return fields[i+1]
		}
	}
	return ""
}
