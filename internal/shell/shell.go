// Package shell builds POSIX shell command text for tmux.
package shell

import "strings"

// Quote returns s as one single-quoted shell word.
//
// The result is embedded in a command string that tmux passes to `sh -c`, so a
// literal single quote closes the word and is re-opened around a double-quoted
// quote: a'b becomes 'a'"'"'b'. A backslash-escaped closing quote only works in
// code a shell has already parsed, not inside a string that is itself
// single-quoted.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}
