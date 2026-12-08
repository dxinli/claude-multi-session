package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultIncludesProjectsDir(t *testing.T) {
	cfg, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	want, err := DefaultProjectsDir()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProjectsDir != want {
		t.Fatalf("ProjectsDir = %q, want %q", cfg.ProjectsDir, want)
	}
	if filepath.Base(want) != "projects" || filepath.Base(filepath.Dir(want)) != ".claude" {
		t.Fatalf("DefaultProjectsDir = %q, want ~/.claude/projects", want)
	}
}

// TestLoadFillsProjectsDir keeps an existing config file working after the
// field was added: Load fills the default and persists it.
func TestLoadFillsProjectsDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	raw := map[string]any{
		"port":     4281,
		"token":    "test-token",
		"roots":    []string{dir},
		"stateDir": filepath.Join(dir, "state"),
	}
	data, _ := json.Marshal(raw)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, created, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if created {
		t.Fatal("Load created a config file that already existed")
	}
	want, err := DefaultProjectsDir()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ProjectsDir != want {
		t.Fatalf("ProjectsDir = %q, want %q", cfg.ProjectsDir, want)
	}

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded Config
	if err := json.Unmarshal(saved, &reloaded); err != nil {
		t.Fatal(err)
	}
	if reloaded.ProjectsDir != want {
		t.Fatalf("saved projectsDir = %q, want %q", reloaded.ProjectsDir, want)
	}
}
