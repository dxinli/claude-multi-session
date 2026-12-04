package claude

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	versionTimeout = 10 * time.Second
	updateTimeout  = 5 * time.Minute
)

// versionPattern matches the version token in `claude --version` output, which
// looks like "2.1.336 (Claude Code)".
var versionPattern = regexp.MustCompile(`(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)\b`)

// ParseVersion extracts the version from the output of `claude --version`.
// The CLI prints the version together with a product suffix, and older or
// wrapped builds may prefix it differently.
func ParseVersion(output string) (string, error) {
	m := versionPattern.FindStringSubmatch(output)
	if m == nil {
		trimmed := strings.TrimSpace(output)
		if trimmed == "" {
			return "", errors.New("`claude --version` 没有输出，无法解析版本")
		}
		return "", fmt.Errorf("无法从 `claude --version` 输出解析版本: %q", trimmed)
	}
	return m[1], nil
}

// Version runs `claude --version` at path and returns the parsed version.
func Version(ctx context.Context, path string) (string, error) {
	out, err := run(ctx, path, versionTimeout, "--version")
	if err != nil {
		if detail := strings.TrimSpace(out); detail != "" {
			return "", fmt.Errorf("%w: %s", err, detail)
		}
		return "", err
	}
	return ParseVersion(out)
}

// Update runs `claude update` at path and returns its combined output. A
// non-zero exit still returns the output so the caller can show what the CLI
// printed before it failed.
func Update(ctx context.Context, path string) (string, error) {
	return run(ctx, path, updateTimeout, "update")
}

// run executes the claude CLI directly, without a shell, so arguments and the
// path are passed through unchanged. Capturing stdout and stderr together keeps
// the update progress and its errors in the order the CLI printed them.
//
// WaitDelay bounds the wait for the output pipe: if a killed child leaves a
// helper process holding stdout open, CombinedOutput would otherwise block
// until that helper exits, so a timeout would never reach the page.
func run(ctx context.Context, path string, timeout time.Duration, args ...string) (string, error) {
	if path == "" {
		return "", errors.New("未配置 claude 可执行文件")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, path, args...)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	text := string(out)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return text, fmt.Errorf("`claude %s` 超时（%s）", strings.Join(args, " "), timeout)
	case ctx.Err() != nil:
		return text, fmt.Errorf("`claude %s` 被取消: %w", strings.Join(args, " "), ctx.Err())
	case err != nil:
		return text, fmt.Errorf("`claude %s` 失败: %w", strings.Join(args, " "), err)
	}
	return text, nil
}
