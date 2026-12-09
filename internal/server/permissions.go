package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/dxinli/claude-multi-session/internal/hooks"
	"github.com/dxinli/claude-multi-session/internal/session"
)

// defaultPermissionTimeout matches the 600-second HTTP hook timeout in the
// per-session settings. A request that waits longer than this fails open: the
// page is gone or asleep, so Claude must show its native prompt.
const defaultPermissionTimeout = 600 * time.Second

// permissionRetention keeps an answered card ID around briefly, so a duplicate
// decision gets 409 instead of looking like an unknown (expired) card.
const permissionRetention = 10 * time.Minute

// Decisions the page can send. "terminal" means "do not decide for me"; the
// hook answers with no decision and the native TUI prompt appears.
const (
	decisionAllow    = "allow"
	decisionDeny     = "deny"
	decisionTerminal = "terminal"
	decisionTimeout  = "timeout"
	decisionCancel   = "cancel"
)

var (
	// errPermissionNotFound covers both unknown and expired cards.
	errPermissionNotFound = errors.New("权限卡片不存在或已过期")
	// errPermissionAnswered means the card already received a decision.
	errPermissionAnswered = errors.New("权限卡片已经处理")
	// errPermissionBadDecision means the posted decision is not one of the three.
	errPermissionBadDecision = errors.New("decision 必须是 allow、deny 或 terminal")
)

// PermissionCard is one pending approval, exposed to the page.
type PermissionCard struct {
	// ID is a short, stable hash of Claude Session ID + tool name + tool input.
	// PermissionRequest has no tool_use_id.
	ID                    string          `json:"id"`
	SessionID             string          `json:"sessionId"`
	ClaudeSessionID       string          `json:"claudeSessionId"`
	ToolName              string          `json:"toolName"`
	ToolInput             json.RawMessage `json:"toolInput,omitempty"`
	PermissionSuggestions json.RawMessage `json:"permissionSuggestions,omitempty"`
	PermissionMode        string          `json:"permissionMode,omitempty"`
	Cwd                   string          `json:"cwd,omitempty"`
	CreatedAt             time.Time       `json:"createdAt"`
}

// pendingPermission is the registry side of a card: the waiter wakes on done
// and reads decision.
type pendingPermission struct {
	card     PermissionCard
	deadline time.Time
	done     chan struct{}
	decision string
}

// permissionRegistry holds permission cards that have not been decided yet.
// It is in memory only: after a service restart the hook call is gone anyway
// and Claude's native prompt is the fallback.
type permissionRegistry struct {
	mu       sync.Mutex
	now      func() time.Time
	cards    map[string]*pendingPermission
	answered map[string]time.Time
}

func newPermissionRegistry() *permissionRegistry {
	return &permissionRegistry{
		now:      time.Now,
		cards:    make(map[string]*pendingPermission),
		answered: make(map[string]time.Time),
	}
}

// permissionCardID derives the stable card ID Claude's payload supports:
// session_id + tool_name + tool_input. The hex is shortened because it only
// names a card within one service process.
func permissionCardID(claudeSessionID, toolName string, toolInput json.RawMessage) string {
	h := sha256.New()
	h.Write([]byte(claudeSessionID))
	h.Write([]byte{0})
	h.Write([]byte(toolName))
	h.Write([]byte{0})
	h.Write(toolInput)
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// add registers a card. Identical pending (or recently answered) cards get a
// numeric suffix instead of colliding, so two Claude tool calls with the same
// shape remain independently answerable.
func (r *permissionRegistry) add(card PermissionCard, timeout time.Duration) *pendingPermission {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()

	base := permissionCardID(card.ClaudeSessionID, card.ToolName, card.ToolInput)
	id := base
	for n := 2; ; n++ {
		_, pending := r.cards[id]
		_, answered := r.answered[id]
		if !pending && !answered {
			break
		}
		id = base + "-" + strconv.Itoa(n)
	}
	card.ID = id
	if card.CreatedAt.IsZero() {
		card.CreatedAt = r.now()
	}
	p := &pendingPermission{
		card:     card,
		deadline: r.now().Add(timeout),
		done:     make(chan struct{}),
	}
	r.cards[id] = p
	return p
}

// list returns the pending cards, optionally for one Session. Expired cards are
// swept first; their handler wakes with the timeout decision.
func (r *permissionRegistry) list(sessionID string) []PermissionCard {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	out := make([]PermissionCard, 0, len(r.cards))
	for _, p := range r.cards {
		if sessionID != "" && p.card.SessionID != sessionID {
			continue
		}
		out = append(out, p.card)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// count reports how many cards are still pending for one Session. The handler
// keeps Activity at 需要你 while another card remains.
func (r *permissionRegistry) count(sessionID string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	n := 0
	for _, p := range r.cards {
		if p.card.SessionID == sessionID {
			n++
		}
	}
	return n
}

// resolve answers a card. Unknown and expired cards are not found; a card that
// already got a decision is a conflict.
func (r *permissionRegistry) resolve(id, decision string) (PermissionCard, error) {
	if decision != decisionAllow && decision != decisionDeny && decision != decisionTerminal {
		return PermissionCard{}, errPermissionBadDecision
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pruneLocked()
	p, ok := r.cards[id]
	if !ok {
		if _, answered := r.answered[id]; answered {
			return PermissionCard{}, errPermissionAnswered
		}
		return PermissionCard{}, errPermissionNotFound
	}
	p.decision = decision
	delete(r.cards, id)
	r.answered[id] = r.now()
	close(p.done)
	return p.card, nil
}

// expire removes a card that timed out or whose request was cancelled and wakes
// its waiter. It reports false when the card was resolved concurrently.
func (r *permissionRegistry) expire(id, decision string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.cards[id]
	if !ok {
		return "", false
	}
	p.decision = decision
	delete(r.cards, id)
	close(p.done)
	return decision, true
}

// pruneLocked expires overdue cards and forgets old tombstones. The caller
// holds r.mu.
func (r *permissionRegistry) pruneLocked() {
	now := r.now()
	for id, p := range r.cards {
		if now.After(p.deadline) {
			p.decision = decisionTimeout
			delete(r.cards, id)
			close(p.done)
		}
	}
	for id, at := range r.answered {
		if now.Sub(at) > permissionRetention {
			delete(r.answered, id)
		}
	}
}

// await blocks until the page answers, the timeout fires, or the request is
// cancelled. A resolution that races the timer is read back with readDecision.
func (p *pendingPermission) await(ctx context.Context, timeout time.Duration) string {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.done:
		return p.decision
	case <-timer.C:
		return decisionTimeout
	case <-ctx.Done():
		return decisionCancel
	}
}

// cancelAll fails every pending card open. Shutdown calls it so graceful stop
// does not wait for the 600-second hook timeout.
func (r *permissionRegistry) cancelAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.cards {
		p.decision = decisionCancel
		delete(r.cards, id)
		close(p.done)
	}
}

// cancelSession fails every pending card for one Session open. SessionEnd calls
// it: the conversation is over, so a card must not keep a hook or a page
// waiting. Other Sessions' cards are untouched.
func (r *permissionRegistry) cancelSession(sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.cards {
		if p.card.SessionID != sessionID {
			continue
		}
		p.decision = decisionCancel
		delete(r.cards, id)
		close(p.done)
	}
}

// settle resolves a timeout/cancel race: if the card is still pending it is
// expired with that decision; otherwise the concurrent decision wins.
func (r *permissionRegistry) settle(p *pendingPermission, decision string) string {
	if d, expired := r.expire(p.card.ID, decision); expired {
		return d
	}
	<-p.done
	return p.decision
}

// permissionFrame is one server → page frame for the approval flow.
type permissionFrame struct {
	Type      string           `json:"type"`
	SessionID string           `json:"sessionId"`
	Activity  session.Activity `json:"activity,omitempty"`
	Card      *PermissionCard  `json:"card,omitempty"`
	CardID    string           `json:"cardId,omitempty"`
	Decision  string           `json:"decision,omitempty"`
}

// broadcastPermission publishes a new card to the page's event stream.
func (s *Server) broadcastPermission(sessionID string, card PermissionCard, activity session.Activity) {
	data, err := json.Marshal(permissionFrame{
		Type:      "permission",
		SessionID: sessionID,
		Activity:  activity,
		Card:      &card,
	})
	if err != nil {
		s.log.Error("编码权限事件失败", "id", sessionID, "err", err)
		return
	}
	s.hub.broadcast(sessionID, data)
}

// broadcastPermissionResolved tells every page to drop the card. decision is
// allow/deny/terminal/timeout/cancel.
func (s *Server) broadcastPermissionResolved(sessionID, cardID, decision string, activity session.Activity) {
	data, err := json.Marshal(permissionFrame{
		Type:      "permission_resolved",
		SessionID: sessionID,
		Activity:  activity,
		CardID:    cardID,
		Decision:  decision,
	})
	if err != nil {
		s.log.Error("编码权限处理事件失败", "id", sessionID, "err", err)
		return
	}
	s.hub.broadcast(sessionID, data)
}

// cardFromEvent builds the page-facing card from a PermissionRequest payload.
func cardFromEvent(sessionID string, ev hooks.Event) PermissionCard {
	return PermissionCard{
		SessionID:             sessionID,
		ClaudeSessionID:       ev.SessionID,
		ToolName:              ev.ToolName,
		ToolInput:             ev.ToolInput,
		PermissionSuggestions: ev.PermissionSuggestions,
		PermissionMode:        ev.PermissionMode,
		Cwd:                   ev.CWD,
	}
}

// permissionHookResponse is the allow/deny answer Claude expects on the
// PermissionRequest HTTP hook. The output shape is hookSpecificOutput.decision,
// not permissionDecision.
type permissionHookResponse struct {
	HookSpecificOutput struct {
		HookEventName string `json:"hookEventName"`
		Decision      struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message,omitempty"`
		} `json:"decision"`
	} `json:"hookSpecificOutput"`
}

func allowHookResponse() permissionHookResponse {
	var resp permissionHookResponse
	resp.HookSpecificOutput.HookEventName = "PermissionRequest"
	resp.HookSpecificOutput.Decision.Behavior = "allow"
	return resp
}

func denyHookResponse(message string) permissionHookResponse {
	var resp permissionHookResponse
	resp.HookSpecificOutput.HookEventName = "PermissionRequest"
	resp.HookSpecificOutput.Decision.Behavior = "deny"
	resp.HookSpecificOutput.Decision.Message = message
	return resp
}
