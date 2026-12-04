package claude

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dxinli/claude-multi-session/internal/shell"
)

func TestPaneCommandShape(t *testing.T) {
	cases := []struct {
		name    string
		resume  bool
		wantArg string
	}{
		{"new conversation", false, `--session-id '3f2b8c1e-0000-4000-8000-000000000000'`},
		{"resume", true, `--resume '3f2b8c1e-0000-4000-8000-000000000000'`},
	}
	for _, c := range cases {
		got := PaneCommand("/home/sakura/.local/bin/claude", "3f2b8c1e-0000-4000-8000-000000000000", "/home/sakura/code/app", c.resume)
		wantInner := `cd '/home/sakura/code/app' && exec '/home/sakura/.local/bin/claude' ` + c.wantArg
		want := "unset PATH; exec \"$SHELL\" -lic " + shell.Quote(wantInner)
		if got != want {
			t.Errorf("%s: PaneCommand = %q, want %q", c.name, got, want)
		}
		if !strings.HasPrefix(got, `unset PATH; exec "$SHELL" -lic `) {
			t.Errorf("%s: pane command does not unset PATH and use a login shell: %q", c.name, got)
		}
	}
}

func TestPaneCommandEscapesClaudeInQuotes(t *testing.T) {
	got := PaneCommand("/home/sakura/bin/claude'beta", "id", "/home/sakura/it's a dir", false)
	if strings.Contains(got, `'\''`) {
		t.Fatalf("pane command uses '\\'' inside a single-quoted string; sh would keep it literal: %q", got)
	}
	if !strings.Contains(got, `'"'"'`) {
		t.Fatalf("pane command = %q, want single quotes escaped as %q", got, `'"'"'`)
	}
}

// TestPaneCommandParsesUnderSh is the property that matters: tmux hands the
// string to sh -c, and after two levels of quoting the login shell must still
// run `cd <cwd> && exec <claude> --session-id <id>`. The fake claude prints its
// argv so the test sees exactly what reached it. No real claude runs.
func TestPaneCommandParsesUnderSh(t *testing.T) {
	if _, err := exec.LookPath("/bin/sh"); err != nil {
		t.Skip("没有 /bin/sh")
	}
	dir := t.TempDir()
	fakeClaude := filepath.Join(dir, "fake claude's bin")
	if err := exec.Command("/bin/sh", "-c",
		"mkdir -p "+shell.Quote(dir)+" && printf '#!/bin/sh\\nprintf \"%%s|\" \"$PWD\" \"$@\"\\n' > "+
			shell.Quote(fakeClaude)+" && chmod +x "+shell.Quote(fakeClaude)).Run(); err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(dir, "work dir's")
	if err := exec.Command("/bin/sh", "-c", "mkdir -p "+shell.Quote(cwd)).Run(); err != nil {
		t.Fatal(err)
	}
	sessionID := "3f2b8c1e-0000-4000-8000-000000000000"

	for _, tc := range []struct {
		name   string
		resume bool
		flag   string
	}{
		{"new conversation", false, "--session-id"},
		{"resume", true, "--resume"},
	} {
		pane := PaneCommand(fakeClaude, sessionID, cwd, tc.resume)
		// The login shell runs PaneCommand's argument; /bin/sh stands in for it so
		// the test does not depend on the user's shell startup files.
		cmd := exec.Command("/bin/sh", "-c", pane)
		cmd.Env = append(cmd.Environ(), "SHELL=/bin/sh")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: pane command failed: %v", tc.name, err)
		}
		got := strings.TrimSpace(string(out))
		want := cwd + "|" + tc.flag + "|" + sessionID + "|"
		if !strings.HasSuffix(got, want) {
			t.Fatalf("%s: fake claude saw %q, want it to end with %q; pane command was %q", tc.name, got, want, pane)
		}
	}
}
