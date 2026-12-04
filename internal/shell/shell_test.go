package shell

import (
	"os/exec"
	"strings"
	"testing"
)

func TestQuote(t *testing.T) {
	cases := map[string]string{
		"/home/sakura/.local/bin/claude": "'/home/sakura/.local/bin/claude'",
		"it's":                           `'it'"'"'s'`,
		"a b":                            "'a b'",
		"":                               "''",
		"/tmp/fifo with spaces":          "'/tmp/fifo with spaces'",
		"quote'and'several":              `'quote'"'"'and'"'"'several'`,
	}
	for in, want := range cases {
		if got := Quote(in); got != want {
			t.Errorf("Quote(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestQuoteSurvivesShellParsing checks the property that matters: the quoted
// word comes back unchanged when a real sh parses it as part of a command that
// is itself a single-quoted argument of an outer sh -c.
func TestQuoteSurvivesShellParsing(t *testing.T) {
	values := []string{
		"/home/sakura/.local/bin/claude",
		"it's",
		"a b",
		"quote'and'several",
		`back\slash and $dollar`,
	}
	for _, v := range values {
		inner := "printf '%s' " + Quote(v)
		// Two levels: the top sh parses the command the way tmux does, then a
		// second sh, standing in for the login shell, parses the inner string.
		got, err := runShell("exec /bin/sh -c " + Quote(inner))
		if err != nil {
			t.Fatalf("shell failed for %q: %v", v, err)
		}
		if got != v {
			t.Errorf("value %q came back as %q", v, got)
		}
	}
}

// runShell runs cmd with /bin/sh -c, the way tmux runs a pane command.
func runShell(cmd string) (string, error) {
	out, err := exec.Command("/bin/sh", "-c", cmd).Output()
	return strings.TrimSpace(string(out)), err
}
