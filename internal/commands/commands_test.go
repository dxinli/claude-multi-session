package commands

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func names(cmds []Command) map[string]Command {
	out := make(map[string]Command, len(cmds))
	for _, c := range cmds {
		out[c.Name] = c
	}
	return out
}

func TestDiscoverBuiltins(t *testing.T) {
	cmds := Discover(t.TempDir(), t.TempDir())
	got := names(cmds)
	for _, want := range []string{"compact", "model", "ship", "steward", "context"} {
		if _, ok := got[want]; !ok {
			t.Errorf("builtin %q missing from %v", want, cmds)
		}
	}
	if got["ship"].Source != "builtin" {
		t.Errorf("ship source = %q, want builtin", got["ship"].Source)
	}
}

func TestDiscoverProjectAndUserCommands(t *testing.T) {
	cwd := t.TempDir()
	home := t.TempDir()
	write(t, filepath.Join(cwd, ".claude", "commands", "deploy.md"), "---\ndescription: 部署到预发\n---\nRun it.\n")
	write(t, filepath.Join(cwd, ".claude", "commands", "frontend", "component.md"), "---\ndescription: 新建组件\n---\n")
	write(t, filepath.Join(home, ".claude", "commands", "personal.md"), "---\ndescription: 个人命令\n---\n")

	got := names(Discover(cwd, home))
	if c := got["deploy"]; c.Description != "部署到预发" || c.Source != "project" {
		t.Errorf("deploy = %+v", c)
	}
	if c := got["frontend:component"]; c.Description != "新建组件" || c.Source != "project" {
		t.Errorf("frontend:component = %+v", c)
	}
	if c := got["personal"]; c.Description != "个人命令" || c.Source != "user" {
		t.Errorf("personal = %+v", c)
	}
}

func TestDiscoverProjectOverridesBuiltin(t *testing.T) {
	cwd := t.TempDir()
	write(t, filepath.Join(cwd, ".claude", "commands", "compact.md"), "---\ndescription: 项目专用压缩\n---\n")

	cmds := Discover(cwd, t.TempDir())
	var seen int
	for _, c := range cmds {
		if c.Name != "compact" {
			continue
		}
		seen++
		if c.Description != "项目专用压缩" || c.Source != "project" {
			t.Errorf("compact = %+v", c)
		}
	}
	if seen != 1 {
		t.Errorf("compact appears %d times, want once", seen)
	}
}

func TestDiscoverSkills(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".claude", "skills", "ship", "SKILL.md"), "---\ndescription: 提交并开 PR\n---\n")
	got := names(Discover(t.TempDir(), home))
	if c := got["ship"]; c.Description != "提交并开 PR" || c.Source != "skill" {
		t.Errorf("ship = %+v, want the skill to override the builtin description", c)
	}
}

func TestDiscoverIgnoresNonMarkdownAndHidden(t *testing.T) {
	cwd := t.TempDir()
	base := filepath.Join(cwd, ".claude", "commands")
	write(t, filepath.Join(base, "notes.txt"), "not a command\n")
	write(t, filepath.Join(base, ".hidden", "secret.md"), "---\ndescription: hidden\n---\n")
	got := names(Discover(cwd, t.TempDir()))
	if _, ok := got[".hidden:secret"]; ok {
		t.Fatalf("hidden command leaked into %v", got)
	}
	if _, ok := got["notes"]; ok {
		t.Fatalf("notes.txt became a command")
	}
}
