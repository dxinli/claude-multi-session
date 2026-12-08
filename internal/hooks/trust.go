package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// trustConfig is the small part of ~/.claude.json this service reads.
type trustConfig struct {
	Projects map[string]struct {
		HasTrustDialogAccepted bool `json:"hasTrustDialogAccepted"`
	} `json:"projects"`
}

// WorkspaceTrusted reports whether Claude Code has accepted the workspace
// trust dialog for cwd. Hooks in settings files do not run before that dialog
// is accepted, so the page uses this to explain why events are missing. The
// global config is only read, never written (ADR-0006).
func WorkspaceTrusted(cwd string) bool {
	return TrustedIn(configPath(), cwd)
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
// ancestor that has an entry. Claude Code records trust for the directory the
// TUI was started in, which is usually the git repository root; walking up lets
// a Session started in a subdirectory inherit that decision. An exact match
// wins, including an explicit false.
func TrustedIn(config, cwd string) bool {
	if config == "" || cwd == "" {
		return false
	}
	data, err := os.ReadFile(config)
	if err != nil {
		return false
	}
	var cfg trustConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false
	}
	dir, err := filepath.Abs(cwd)
	if err != nil {
		dir = cwd
	}
	dir = filepath.Clean(dir)
	for {
		if project, ok := cfg.Projects[dir]; ok {
			return project.HasTrustDialogAccepted
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
