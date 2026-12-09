package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// trustConfig is the small part of ~/.claude.json this service reads.
type trustConfig struct {
	Projects map[string]struct {
		HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
	} `json:"projects"`
}

// trustCache keeps the parsed project trust map between list polls. The file is
// read-only to us and can be large, so keying on path + mtime + size avoids
// re-reading and re-parsing it for every Session on every 5-second refresh. A
// rewrite (Claude accepting a new trust dialog) changes the key.
type trustCacheEntry struct {
	path     string
	modTime  time.Time
	size     int64
	projects map[string]bool
}

var (
	trustMu     sync.Mutex
	trustCached trustCacheEntry
)

// WorkspaceTrusted reports whether Claude Code has accepted the workspace
// trust dialog for cwd. Hooks in settings files do not run before that dialog
// is accepted, so the page uses this to explain why events are missing. The
// global config is only read, never written (ADR-0006).
func WorkspaceTrusted(cwd string) bool {
	path := configPath()
	if path == "" || cwd == "" {
		return false
	}
	st, err := os.Stat(path)
	if err != nil {
		return false
	}

	trustMu.Lock()
	if trustCached.path == path && trustCached.modTime.Equal(st.ModTime()) && trustCached.size == st.Size() {
		projects := trustCached.projects
		trustMu.Unlock()
		return lookupTrust(projects, cwd)
	}
	trustMu.Unlock()

	projects, err := readTrustProjects(path)
	if err != nil {
		return false
	}
	trustMu.Lock()
	trustCached = trustCacheEntry{
		path:     path,
		modTime:  st.ModTime(),
		size:     st.Size(),
		projects: projects,
	}
	trustMu.Unlock()
	return lookupTrust(projects, cwd)
}

// configPath returns the Claude Code config file. CLAUDE_CONFIG_DIR relocates
// the config directory, so a service running under an override reads the same
// file as the claude process it started.
func configPath() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, ".claude.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude.json")
}

// TrustedIn reports whether config's projects map trusts cwd or its nearest
// ancestor that has an entry. It is the uncached, pure-ish seam used by tests;
// WorkspaceTrusted wraps it with the mtime cache. Claude Code records trust for
// the directory the TUI was started in, usually the git repository root;
// walking up lets a Session started in a subdirectory inherit that decision. An
// exact match wins, including an explicit false.
func TrustedIn(config, cwd string) bool {
	if config == "" || cwd == "" {
		return false
	}
	projects, err := readTrustProjects(config)
	if err != nil {
		return false
	}
	return lookupTrust(projects, cwd)
}

func readTrustProjects(config string) (map[string]bool, error) {
	data, err := os.ReadFile(config)
	if err != nil {
		return nil, err
	}
	var cfg trustConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	projects := make(map[string]bool, len(cfg.Projects))
	for dir, project := range cfg.Projects {
		projects[dir] = project.HasTrustDialogAccepted
	}
	return projects, nil
}

// lookupTrust walks from cwd to the filesystem root. The first directory with
// an entry decides, so an explicit false on a subdirectory overrides a trusted
// parent.
func lookupTrust(projects map[string]bool, cwd string) bool {
	dir, err := filepath.Abs(cwd)
	if err != nil {
		dir = cwd
	}
	dir = filepath.Clean(dir)
	for {
		if trusted, ok := projects[dir]; ok {
			return trusted
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
