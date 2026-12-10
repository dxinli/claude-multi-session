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
		got := PaneCommand("/home/sakura/.local/bin/claude", "3f2b8c1e-0000-4000-8000-000000000000", "/home/sakura/code/app", c.resume, "")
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
	got := PaneCommand("/home/sakura/bin/claude'beta", "id", "/home/sakura/it's a dir", false, "")
	if strings.Contains(got, `'\''`) {
		t.Fatalf("pane command uses '\\'' inside a single-quoted string; sh would keep it literal: %q", got)
	}
	if !strings.Contains(got, `'"'"'`) {
		t.Fatalf("pane command = %q, want single quotes escaped as %q", got, `'"'"'`)
	}
}

// TestPaneCommandInjectsSettings checks the hooks wiring: --settings carries
// the per-session file in the argv (the token is in the file, not the argv),
// and the two flags that would disable hooks never appear.
func TestPaneCommandInjectsSettings(t *testing.T) {
	got := PaneCommand("/opt/claude", "id", "/work", false, "/state/settings/s1.json")
	if !strings.Contains(got, "--settings") || !strings.Contains(got, "/state/settings/s1.json") {
		t.Fatalf("pane command = %q, want --settings with the settings path", got)
	}
	for _, forbidden := range []string{"--bare", "--safe-mode"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("pane command = %q, must not use %s", got, forbidden)
		}
	}

	// No settings file (hooks not configured) leaves the old shape intact.
	without := PaneCommand("/opt/claude", "id", "/work", false, "")
	if strings.Contains(without, "--settings") {
		t.Fatalf("pane command = %q, want no --settings when there is no file", without)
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
	settings := filepath.Join(dir, "state dir's", "s1.json")

	for _, tc := range []struct {
		name     string
		resume   bool
		flag     string
		settings string
	}{
		{"new conversation", false, "--session-id", ""},
		{"resume", true, "--resume", ""},
		{"with hook settings", false, "--session-id", settings},
	} {
		pane := PaneCommand(fakeClaude, sessionID, cwd, tc.resume, tc.settings)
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
		if tc.settings != "" {
			want += "--settings|" + tc.settings + "|"
		}
		if !strings.HasSuffix(got, want) {
			t.Fatalf("%s: fake claude saw %q, want it to end with %q; pane command was %q", tc.name, got, want, pane)
		}
	}
}

// TestPaneCommandWithLaunchOptions checks the New Session flags: the permission
// mode and model reach claude, and both are quoted for the login shell.
func TestPaneCommandWithLaunchOptions(t *testing.T) {
	got := PaneCommandWithOptions("/opt/claude", "id", "/work", false, "",
		LaunchOptions{PermissionMode: "acceptEdits", Model: "a model with spaces"})
	for _, want := range []string{"--permission-mode", "'acceptEdits'", "--model", "'a model with spaces'"} {
		if !strings.Contains(got, want) {
			t.Fatalf("pane command = %q, want %q", got, want)
		}
	}
	empty := PaneCommandWithOptions("/opt/claude", "id", "/work", false, "", LaunchOptions{})
	for _, forbidden := range []string{"--permission-mode", "--model"} {
		if strings.Contains(empty, forbidden) {
			t.Fatalf("pane command without options = %q, must not contain %s", empty, forbidden)
		}
	}
}
