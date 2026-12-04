// Package claude locates and inspects the claude CLI.
package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// ResolvePath returns the path of the claude executable. A non-empty
// configured path is used as is when it is executable. Otherwise the
// conventional ~/.local/bin/claude and PATH are tried.
func ResolvePath(configured string) (string, error) {
	if configured != "" {
		if isExecutable(configured) {
			return configured, nil
		}
		return "", fmt.Errorf("claude 路径不可执行: %s", configured)
	}

	var tried []string
	if home, err := os.UserHomeDir(); err == nil {
		candidate := filepath.Join(home, ".local", "bin", "claude")
		tried = append(tried, candidate)
		if isExecutable(candidate) {
			return candidate, nil
		}
	}
	if found, err := exec.LookPath("claude"); err == nil {
		return found, nil
	}
	tried = append(tried, "PATH 中的 claude")
	return "", fmt.Errorf("找不到 claude 可执行文件（已尝试: %v）", tried)
}

func isExecutable(path string) bool {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return false
	}
	return st.Mode()&0o111 != 0
}
