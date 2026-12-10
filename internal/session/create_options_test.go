package session

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// TestCreateWithLaunchOptions checks that the New Session choices land in the
// metadata and the API view, and survive a service restart.
func TestCreateWithLaunchOptions(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	s, err := m.CreateWithOptions(ctx, CreateOptions{
		Name:           "chosen",
		Cwd:            t.TempDir(),
		PermissionMode: "acceptEdits",
		Model:          "sonnet",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), s.Meta().ID) })
	meta := s.Meta()
	if meta.PermissionMode != "acceptEdits" || meta.Model != "sonnet" {
		t.Fatalf("meta = %+v, want acceptEdits/sonnet", meta)
	}
	info := s.Info()
	if info.PermissionMode != "acceptEdits" || info.Model != "sonnet" {
		t.Fatalf("info = %+v, want the launch options", info)
	}

	// A reload reads the same choices back from sessions.json.
	reloaded, _ := newTestManagerAt(t, parentOfStateDir(m))
	got, ok := reloaded.Get(meta.ID)
	if !ok {
		t.Fatal("reload dropped the Session")
	}
	if got.Meta().PermissionMode != "acceptEdits" || got.Meta().Model != "sonnet" {
		t.Fatalf("reloaded meta = %+v, want acceptEdits/sonnet", got.Meta())
	}
}

// TestCreateResumedRejectsClaudeSessionInUse keeps the duplicate-resume guard:
// two panes must never append to the same Transcript.
func TestCreateResumedRejectsClaudeSessionInUse(t *testing.T) {
	skipWithoutTmux(t)
	ctx := context.Background()
	m, _ := newTestManager(t)
	first, err := m.Create(ctx, "first", t.TempDir())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _ = m.Close(context.Background(), first.Meta().ID) })
	id := first.Meta().ClaudeSessionID
	if id == "" {
		t.Fatal("created Session has no Claude Session ID")
	}
	if _, err := m.CreateResumed(ctx, "second", t.TempDir(), id); !errors.Is(err, ErrClaudeSessionInUse) {
		t.Fatalf("duplicate resume error = %v, want ErrClaudeSessionInUse", err)
	}
}

// TestCreateWithInvalidLaunchOptions checks the validation boundary.
func TestCreateWithInvalidLaunchOptions(t *testing.T) {
	m, _ := newTestManager(t)
	_, err := m.CreateWithOptions(context.Background(), CreateOptions{
		Cwd:            t.TempDir(),
		PermissionMode: "yolo",
	})
	if err == nil || !strings.Contains(err.Error(), "权限模式") {
		t.Fatalf("invalid mode error = %v, want a permission-mode error", err)
	}
	_, err = m.CreateWithOptions(context.Background(), CreateOptions{
		Cwd:   t.TempDir(),
		Model: "a\nb",
	})
	if err == nil {
		t.Fatal("model with a newline was accepted")
	}
}
