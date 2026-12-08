// Package config loads and persists the service configuration.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config is the content of config.json.
type Config struct {
	Port       int      `json:"port"`
	Token      string   `json:"token"`
	Roots      []string `json:"roots"`
	ClaudePath string   `json:"claudePath"`
	StateDir   string   `json:"stateDir"`
	// ProjectsDir is where Claude Code writes per-project JSONL transcripts.
	ProjectsDir string `json:"projectsDir"`
}

// Dir returns the directory that holds the configuration file.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "claude-multi-session"), nil
}

// DefaultProjectsDir returns the directory that holds Claude Code transcripts.
func DefaultProjectsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "projects"), nil
}

// DefaultStateDir returns the state directory.
func DefaultStateDir() (string, error) {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "claude-multi-session"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "claude-multi-session"), nil
}

// Default returns a configuration with sensible values and a fresh token.
func Default() (Config, error) {
	stateDir, err := DefaultStateDir()
	if err != nil {
		return Config{}, err
	}
	token, err := GenerateToken()
	if err != nil {
		return Config{}, err
	}
	projectsDir, err := DefaultProjectsDir()
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		Port:        4281,
		Token:       token,
		StateDir:    stateDir,
		ProjectsDir: projectsDir,
		Roots:       defaultRoots(),
	}
	return cfg, nil
}

func defaultRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	project := filepath.Join(home, "code", "project")
	if st, err := os.Stat(project); err == nil && st.IsDir() {
		return []string{project}
	}
	return []string{home}
}

// GenerateToken returns a 32-byte random token, hex encoded.
func GenerateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("读取随机数失败: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Load reads the configuration at path. It creates the file on first run, and
// fills in defaults for missing fields. The file is always 0600. created tells
// the caller whether the file was written for the first time.
func Load(path string) (cfg Config, created bool, err error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		cfg, err = Default()
		if err != nil {
			return Config{}, false, err
		}
		if err := Save(path, cfg); err != nil {
			return Config{}, false, err
		}
		return cfg, true, nil
	}
	if err != nil {
		return Config{}, false, err
	}

	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, false, fmt.Errorf("解析 %s 失败: %w", path, err)
	}

	changed := false
	if cfg.Port == 0 {
		cfg.Port = 4281
		changed = true
	}
	if cfg.StateDir == "" {
		dir, err := DefaultStateDir()
		if err != nil {
			return Config{}, false, err
		}
		cfg.StateDir = dir
		changed = true
	}
	if len(cfg.Roots) == 0 {
		cfg.Roots = defaultRoots()
		changed = true
	}
	if cfg.ProjectsDir == "" {
		dir, err := DefaultProjectsDir()
		if err != nil {
			return Config{}, false, err
		}
		cfg.ProjectsDir = dir
		changed = true
	}
	if cfg.Token == "" {
		token, err := GenerateToken()
		if err != nil {
			return Config{}, false, err
		}
		cfg.Token = token
		changed = true
	}
	if changed {
		if err := Save(path, cfg); err != nil {
			return Config{}, false, err
		}
	}
	return cfg, false, nil
}

// Save writes the configuration atomically with mode 0600.
func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
