package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// closedRetention is how long an explicitly closed Session stays in the
// "最近关闭" list. Closing still kills the tmux session, so the record is only
// enough to start a new conversation (or resume, when the Claude Session ID is
// known).
const closedRetention = 7 * 24 * time.Hour

// ErrClosedNotFound means no recently closed Session has that ID.
var ErrClosedNotFound = errors.New("最近关闭的会话不存在")

// ClosedInfo is the metadata kept for a Session the user explicitly closed.
// tmux is gone; reopening creates a new Managed Session with this Name, Cwd and
// conversation.
type ClosedInfo struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	Cwd             string    `json:"cwd"`
	ClaudeSessionID string    `json:"claudeSessionId,omitempty"`
	Adopted         bool      `json:"adopted,omitempty"`
	ClosedAt        time.Time `json:"closedAt"`
}

func (m *Manager) loadClosed() {
	data, err := os.ReadFile(m.closedPath)
	if err != nil {
		return
	}
	var list []ClosedInfo
	if err := json.Unmarshal(data, &list); err != nil {
		m.opts.Logger.Error("解析 closed.json 失败", "err", err)
		return
	}
	for _, c := range list {
		if c.ID != "" {
			m.closed[c.ID] = c
		}
	}
}

// persistClosedLocked writes closed.json. The caller holds m.mu.
func (m *Manager) persistClosedLocked() {
	list := make([]ClosedInfo, 0, len(m.closed))
	for _, c := range m.closed {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ClosedAt.After(list[j].ClosedAt) })
	if err := writeJSONAtomic(m.closedPath, list); err != nil {
		m.opts.Logger.Error("写 closed.json 失败", "err", err)
	}
}

// Closed returns the explicitly closed Sessions, newest first.
func (m *Manager) Closed() []ClosedInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]ClosedInfo, 0, len(m.closed))
	for _, c := range m.closed {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ClosedAt.After(out[j].ClosedAt) })
	return out
}

// recordClosedLocked keeps a closed Session's metadata. The caller holds m.mu.
func (m *Manager) recordClosedLocked(meta Meta, adopted bool) {
	if meta.ID == "" {
		return
	}
	m.closed[meta.ID] = ClosedInfo{
		ID:              meta.ID,
		Name:            meta.Name,
		Cwd:             meta.Cwd,
		ClaudeSessionID: meta.ClaudeSessionID,
		Adopted:         adopted,
		ClosedAt:        time.Now(),
	}
	m.persistClosedLocked()
}

// ReopenClosed starts a new Managed Session from a recently closed record. A
// known conversation resumes it; otherwise the new Session starts empty.
func (m *Manager) ReopenClosed(ctx context.Context, id string) (*Session, error) {
	m.mu.Lock()
	c, ok := m.closed[id]
	if !ok {
		m.mu.Unlock()
		return nil, ErrClosedNotFound
	}
	// Remove the record while the new Session starts, so two reopen requests
	// cannot both create a Session from it.
	delete(m.closed, id)
	m.persistClosedLocked()
	m.mu.Unlock()

	var (
		s   *Session
		err error
	)
	if c.ClaudeSessionID != "" && !c.Adopted {
		s, err = m.CreateResumed(ctx, c.Name, c.Cwd, c.ClaudeSessionID)
	} else {
		s, err = m.Create(ctx, c.Name, c.Cwd)
	}
	if err != nil {
		// The record did not result in a Session: put it back so the user can
		// retry or delete it.
		m.mu.Lock()
		m.closed[id] = c
		m.persistClosedLocked()
		m.mu.Unlock()
		return nil, err
	}
	return s, nil
}

// DeleteClosed forgets a recently closed record permanently.
func (m *Manager) DeleteClosed(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.closed[id]; !ok {
		return ErrClosedNotFound
	}
	delete(m.closed, id)
	m.persistClosedLocked()
	return nil
}

// pruneClosed drops records older than closedRetention. The caller holds m.mu.
func (m *Manager) pruneClosedLocked(now time.Time) bool {
	changed := false
	for id, c := range m.closed {
		if now.Sub(c.ClosedAt) >= closedRetention {
			delete(m.closed, id)
			changed = true
		}
	}
	if changed {
		m.persistClosedLocked()
	}
	return changed
}

// closedPath is where recently closed metadata lives.
func closedPathFor(stateDir string) string {
	return filepath.Join(stateDir, "closed.json")
}
