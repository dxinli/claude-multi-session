package hooks

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTrustConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".claude.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestTrustedInMatchesTheWorkingDirectoryOrAnAncestor covers Claude Code's
// trust keying: it records the directory where the TUI was started, so a
// session in a subdirectory inherits the trusted repository root.
func TestTrustedInMatchesTheWorkingDirectoryOrAnAncestor(t *testing.T) {
	config := writeTrustConfig(t, `{
	  "projects": {
	    "/work/repo": {"hasTrustDialogAccepted": true},
	    "/work/repo/nested": {"hasTrustDialogAccepted": false},
	    "/work/other": {"hasTrustDialogAccepted": false}
	  }
	}`)

	cases := []struct {
		cwd  string
		want bool
	}{
		{"/work/repo", true},
		{"/work/repo/sub/dir", true},
		{"/work/repo/nested", false},
		{"/work/repo/nested/deeper", false},
		{"/work/other", false},
		{"/work/missing", false},
	}
	for _, c := range cases {
		if got := TrustedIn(config, c.cwd); got != c.want {
			t.Errorf("TrustedIn(%q) = %v, want %v", c.cwd, got, c.want)
		}
	}
}

func TestTrustedInMissingOrMalformedConfigIsUntrusted(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.json")
	if TrustedIn(missing, "/work/repo") {
		t.Fatal("a missing config must not be trusted")
	}
	bad := writeTrustConfig(t, "{not json")
	if TrustedIn(bad, "/work/repo") {
		t.Fatal("a malformed config must not be trusted")
	}
	empty := writeTrustConfig(t, `{}`)
	if TrustedIn(empty, "/work/repo") {
		t.Fatal("an empty projects map must not be trusted")
	}
}

// TestWorkspaceTrustedHonorsClaudeConfigDir checks the environment override:
// the service must read the same config file Claude Code reads, and must never
// write it.
func TestWorkspaceTrustedHonorsClaudeConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	config := filepath.Join(dir, ".claude.json")
	if err := os.WriteFile(config, []byte(`{"projects":{"/trusted/repo":{"hasTrustDialogAccepted":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(config)
	if err != nil {
		t.Fatal(err)
	}

	if !WorkspaceTrusted("/trusted/repo") {
		t.Fatal("WorkspaceTrusted did not read $CLAUDE_CONFIG_DIR/.claude.json")
	}
	if WorkspaceTrusted("/untrusted/repo") {
		t.Fatal("WorkspaceTrusted trusted an unknown directory")
	}

	after, err := os.Stat(config)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("WorkspaceTrusted wrote the Claude config; trust is read-only")
	}
}

// TestWorkspaceTrustedPicksUpAChangedConfig checks the cache invalidation: a
// rewrite with a new mtime (Claude accepting trust) must be observed instead of
// serving the previous map for the life of the process.
func TestWorkspaceTrustedPicksUpAChangedConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	config := filepath.Join(dir, ".claude.json")
	if err := os.WriteFile(config, []byte(`{"projects":{"/repo":{"hasTrustDialogAccepted":false}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if WorkspaceTrusted("/repo") {
		t.Fatal("WorkspaceTrusted trusted a false entry")
	}

	if err := os.WriteFile(config, []byte(`{"projects":{"/repo":{"hasTrustDialogAccepted":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(config, future, future); err != nil {
		t.Fatal(err)
	}
	if !WorkspaceTrusted("/repo") {
		t.Fatal("WorkspaceTrusted served a stale cached map after the config changed")
	}
}
