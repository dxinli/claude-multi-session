package claude

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   string
	}{
		{"claude code suffix", "2.1.336 (Claude Code)\n", "2.1.336"},
		{"prefixed", "claude 2.0.14\n", "2.0.14"},
		{"bare", "1.2.3", "1.2.3"},
		{"prerelease", "Claude Code v2.0.0-beta.2\n", "2.0.0-beta.2"},
		{"multiline", "Claude Code\nversion 2.0.10\n", "2.0.10"},
	}
	for _, c := range cases {
		got, err := ParseVersion(c.output)
		if err != nil {
			t.Errorf("%s: ParseVersion(%q) error: %v", c.name, c.output, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s: ParseVersion(%q) = %q, want %q", c.name, c.output, got, c.want)
		}
	}
}

func TestParseVersionWithoutVersion(t *testing.T) {
	for _, output := range []string{"", "   \n", "claude is not installed"} {
		if got, err := ParseVersion(output); err == nil {
			t.Errorf("ParseVersion(%q) = %q, want an error", output, got)
		}
	}
}

// TestVersionRunsVersionFlag checks command construction through the real
// seam: a fake claude records the argv it receives. The path contains a space
// to prove the CLI runs directly, without shell word splitting.
func TestVersionRunsVersionFlag(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	t.Setenv("CMS_TEST_ARGS_FILE", argsFile)
	path := writeFakeClaude(t, filepath.Join(dir, "bin dir"), `
printf '%s' "$*" > "$CMS_TEST_ARGS_FILE"
echo '9.8.7 (Claude Code)'`)

	got, err := Version(context.Background(), path)
	if err != nil {
		t.Fatalf("Version: %v", err)
	}
	if got != "9.8.7" {
		t.Fatalf("Version = %q, want 9.8.7", got)
	}
	if args := readArgs(t, argsFile); args != "--version" {
		t.Fatalf("fake claude received %q, want --version", args)
	}
}

func TestUpdateRunsUpdateSubcommand(t *testing.T) {
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	t.Setenv("CMS_TEST_ARGS_FILE", argsFile)
	path := writeFakeClaude(t, dir, `
printf '%s' "$*" > "$CMS_TEST_ARGS_FILE"
printf 'Checking for updates...\nAlready up to date.\n'`)

	out, err := Update(context.Background(), path)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if args := readArgs(t, argsFile); args != "update" {
		t.Fatalf("fake claude received %q, want update", args)
	}
	for _, want := range []string{"Checking for updates", "Already up to date"} {
		if !strings.Contains(out, want) {
			t.Fatalf("Update output = %q, want it to contain %q", out, want)
		}
	}
}

func TestUpdateReturnsOutputOnFailure(t *testing.T) {
	dir := t.TempDir()
	path := writeFakeClaude(t, dir, `
echo 'update failed: network unreachable'
exit 3`)

	out, err := Update(context.Background(), path)
	if err == nil {
		t.Fatal("Update succeeded, want an error")
	}
	if !strings.Contains(out, "update failed: network unreachable") {
		t.Fatalf("Update output = %q, want the CLI's error text", out)
	}
	if !strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("Update error = %q, want the exit status", err)
	}
}

func TestVersionReportsCommandFailure(t *testing.T) {
	dir := t.TempDir()
	path := writeFakeClaude(t, dir, `
echo 'claude: broken install'
exit 2`)

	got, err := Version(context.Background(), path)
	if err == nil {
		t.Fatalf("Version = %q, want an error", got)
	}
	if !strings.Contains(err.Error(), "claude: broken install") {
		t.Fatalf("Version error = %q, want it to carry the CLI output", err)
	}
}

// TestUpdateStopsAtTimeout checks that a hung update ends with a timeout error
// instead of leaving the web request waiting for up to five minutes.
func TestUpdateStopsAtTimeout(t *testing.T) {
	dir := t.TempDir()
	// The child holds the output pipe open, the way a real CLI stuck on a
	// download would; the deadline must still end the call.
	path := writeFakeClaude(t, dir, `sleep 3`)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Update(ctx, path)
	if err == nil {
		t.Fatal("Update succeeded, want a timeout error")
	}
	// The child ignores SIGTERM while sleeping, so only WaitDelay ends the
	// wait for the pipe. Without it this would take the full 3 seconds.
	if elapsed := time.Since(start); elapsed > 2500*time.Millisecond {
		t.Fatalf("Update took %s, want it to stop when the caller gives up", elapsed)
	}
	if !strings.Contains(err.Error(), "超时") {
		t.Fatalf("Update error = %q, want a timeout error", err)
	}
}

func TestVersionWithoutPath(t *testing.T) {
	if _, err := Version(context.Background(), ""); err == nil {
		t.Fatal("Version with an empty path succeeded, want an error")
	}
}

func writeFakeClaude(t *testing.T, dir, script string) string {
	t.Helper()
	if _, err := exec.LookPath("/bin/sh"); err != nil {
		t.Skip("没有 /bin/sh")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func readArgs(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
