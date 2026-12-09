// Package commands discovers the slash commands offered in the Composer. The
// list mirrors the TUI's completion enough to be useful: a curated set of
// built-ins, then project and user commands from .claude/commands, then skills
// from .claude/skills.
//
// The Composer only completes the name. The command itself is still sent to the
// Attach PTY, so interactive commands keep the TUI's behavior.
package commands

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const maxCommands = 200

// Command is one completion entry. Name has no leading slash.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Source      string `json:"source"`
}

// builtins is the stable command list every Claude Code TUI offers. Descriptions
// are short so the popup stays one line; a custom command with the same name
// overrides the description while keeping this position.
var builtins = []Command{
	{"add-dir", "添加额外工作目录", "builtin"},
	{"agents", "管理子 agent", "builtin"},
	{"bug", "反馈问题", "builtin"},
	{"clear", "清空当前对话", "builtin"},
	{"compact", "压缩上下文", "builtin"},
	{"config", "打开配置", "builtin"},
	{"context", "查看上下文用量", "builtin"},
	{"cost", "查看本次用量", "builtin"},
	{"doctor", "检查安装状态", "builtin"},
	{"exit", "退出会话", "builtin"},
	{"export", "导出对话", "builtin"},
	{"help", "查看帮助", "builtin"},
	{"hooks", "查看 hooks", "builtin"},
	{"ide", "连接 IDE", "builtin"},
	{"init", "生成 CLAUDE.md", "builtin"},
	{"login", "登录账号", "builtin"},
	{"logout", "退出登录", "builtin"},
	{"mcp", "管理 MCP 服务器", "builtin"},
	{"memory", "编辑记忆", "builtin"},
	{"model", "切换模型", "builtin"},
	{"permissions", "权限设置", "builtin"},
	{"plan", "进入计划模式", "builtin"},
	{"plugin", "管理插件", "builtin"},
	{"rewind", "回退对话", "builtin"},
	{"review", "代码审查", "builtin"},
	{"sandbox", "沙箱设置", "builtin"},
	{"security-review", "安全审查", "builtin"},
	{"ship", "提交、推送并开 PR", "builtin"},
	{"skills", "管理技能", "builtin"},
	{"status", "查看会话状态", "builtin"},
	{"statusline", "配置状态栏", "builtin"},
	{"steward", "监视 PR 直至合并", "builtin"},
	{"terminal-setup", "配置终端按键", "builtin"},
	{"todos", "查看待办", "builtin"},
	{"upgrade", "升级 Claude Code", "builtin"},
	{"vim", "编辑器模式", "builtin"},
}

// Discover returns the completion list for cwd. home is the user's home
// directory; tests pass a fixture root.
func Discover(cwd, home string) []Command {
	out := append([]Command{}, builtins...)
	byName := make(map[string]int, len(out))
	for i, c := range out {
		byName[c.Name] = i
	}

	// User commands first, then project commands: a project can refine a
	// user-level command by using the same name.
	custom := append(loadDir(filepath.Join(home, ".claude", "commands"), "user"),
		loadDir(filepath.Join(cwd, ".claude", "commands"), "project")...)
	custom = append(custom, loadSkills(filepath.Join(home, ".claude", "skills"), "skill")...)
	custom = append(custom, loadSkills(filepath.Join(cwd, ".claude", "skills"), "skill")...)

	for _, c := range custom {
		if c.Name == "" {
			continue
		}
		if i, ok := byName[c.Name]; ok {
			// Keep the builtin's position; the local definition is still the
			// one the TUI runs, so take its description and source.
			if c.Description != "" {
				out[i].Description = c.Description
			}
			out[i].Source = c.Source
			continue
		}
		byName[c.Name] = len(out)
		out = append(out, c)
		if len(out) >= maxCommands {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		// Builtins keep their curated order; customs are alphabetical after
		// them so a long list stays findable.
		bi, bj := out[i].Source == "builtin", out[j].Source == "builtin"
		if bi && bj {
			return false
		}
		if bi {
			return true
		}
		if bj {
			return false
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// loadDir reads <dir>/**/*.md. Subdirectories become namespaced names
// (frontend/component.md → frontend:component), matching Claude Code's
// command namespace convention.
func loadDir(dir, source string) []Command {
	if dir == "" {
		return nil
	}
	var out []Command
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, relErr := filepath.Rel(dir, path)
		if relErr != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
				return fs.SkipDir
			}
			if path != dir && strings.Count(filepath.ToSlash(rel), "/") >= 4 {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".md") {
			return nil
		}
		name := strings.TrimSuffix(filepath.ToSlash(rel), ".md")
		// filepath.ToSlash keeps the extension case; trim it case-insensitively.
		if strings.HasSuffix(name, ".MD") {
			name = strings.TrimSuffix(name, ".MD")
		}
		name = strings.ReplaceAll(name, "/", ":")
		if name == "" {
			return nil
		}
		out = append(out, Command{
			Name:        name,
			Description: descriptionOf(path),
			Source:      source,
		})
		if len(out) >= maxCommands {
			return fs.SkipAll
		}
		return nil
	})
	return out
}

// loadSkills reads <dir>/*/SKILL.md. A skill's directory name is the command
// name the TUI lists.
func loadSkills(dir, source string) []Command {
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []Command
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, name, "SKILL.md")
		if _, err := os.Stat(path); err != nil {
			continue
		}
		out = append(out, Command{
			Name:        name,
			Description: descriptionOf(path),
			Source:      source,
		})
		if len(out) >= maxCommands {
			break
		}
	}
	return out
}

// descriptionOf reads the YAML frontmatter's description. Files without
// frontmatter get an empty description rather than their first body line,
// which is usually boilerplate.
func descriptionOf(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	text := string(data)
	if !strings.HasPrefix(text, "---") {
		return ""
	}
	rest := strings.TrimPrefix(text, "---")
	lines := strings.Split(rest, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "---" {
			break
		}
		if !strings.HasPrefix(line, "description:") {
			continue
		}
		v := strings.TrimSpace(strings.TrimPrefix(line, "description:"))
		v = strings.Trim(v, `"'`)
		return v
	}
	return ""
}
