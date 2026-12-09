package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dxinli/claude-multi-session/internal/session"
)

// permissionPayload is the fixture-shaped PermissionRequest Claude sends. It
// has no tool_use_id: the card ID comes from the session, tool and input.
func permissionPayload(sess *session.Session) map[string]any {
	return map[string]any{
		"session_id":             sess.Meta().ClaudeSessionID,
		"cwd":                    sess.Meta().Cwd,
		"hook_event_name":        "PermissionRequest",
		"permission_mode":        "default",
		"tool_name":              "Bash",
		"tool_input":             map[string]any{"command": "rm -rf build"},
		"permission_suggestions": []map[string]any{{"type": "addRules", "rules": []string{"Bash(rm -rf build)"}}},
	}
}

type asyncHookResult struct {
	status int
	body   string
	err    error
}

// postHookAsync issues a hook call in the background: a PermissionRequest
// blocks until the page answers or its timeout expires, so the test can drive
// the page side while Claude waits.
func postHookAsync(t *testing.T, env *testEnv, path, body string) <-chan asyncHookResult {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return postHookCtx(ctx, env, path, body)
}

// postHookCtx is postHookAsync with a caller-owned context, so a test can
// cancel the hook request while it waits.
func postHookCtx(ctx context.Context, env *testEnv, path, body string) <-chan asyncHookResult {
	ch := make(chan asyncHookResult, 1)
	go func() {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, env.srvURL+path, strings.NewReader(body))
		if err != nil {
			ch <- asyncHookResult{err: err}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			ch <- asyncHookResult{err: err}
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		ch <- asyncHookResult{status: resp.StatusCode, body: string(data)}
	}()
	return ch
}

func awaitHook(t *testing.T, ch <-chan asyncHookResult) asyncHookResult {
	t.Helper()
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("hook request failed: %v", res.err)
		}
		return res
	case <-time.After(5 * time.Second):
		t.Fatal("hook request neither resolved nor timed out")
		return asyncHookResult{}
	}
}

type permissionListBody struct {
	Cards []PermissionCard `json:"cards"`
}

func listPermissions(t *testing.T, env *testEnv, sessionID string) []PermissionCard {
	t.Helper()
	path := "/api/permissions"
	if sessionID != "" {
		path += "?session=" + sessionID
	}
	resp, data := env.req(t, http.MethodGet, path, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d (%s), want 200", path, resp.StatusCode, data)
	}
	var body permissionListBody
	if err := json.Unmarshal(data, &body); err != nil {
		t.Fatalf("decode permission list %q: %v", data, err)
	}
	return body.Cards
}

func waitPermissionCards(t *testing.T, env *testEnv, sessionID string, want int) []PermissionCard {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cards := listPermissions(t, env, sessionID)
		if len(cards) == want {
			return cards
		}
		time.Sleep(10 * time.Millisecond)
	}
	cards := listPermissions(t, env, sessionID)
	t.Fatalf("pending cards = %d, want %d: %+v", len(cards), want, cards)
	return nil
}

func sessionActivity(t *testing.T, env *testEnv, id string) session.Activity {
	t.Helper()
	_, data := env.req(t, http.MethodGet, "/api/sessions", "")
	for _, info := range decodeList(t, data) {
		if info.ID == id {
			return info.Activity
		}
	}
	t.Fatal("Session missing from the list")
	return ""
}

// TestPermissionHookAllowBlocksUntilThePageAnswers walks the happy path: the
// hook waits, the card is visible through the pending API while the Session is
// 需要你, allow returns the exact hook response, and the Session clears.
func TestPermissionHookAllowBlocksUntilThePageAnswers(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	cards := waitPermissionCards(t, env, id, 1)
	card := cards[0]
	if card.SessionID != id || card.ClaudeSessionID != sess.Meta().ClaudeSessionID {
		t.Fatalf("card session fields = %+v", card)
	}
	if card.ToolName != "Bash" || !strings.Contains(string(card.ToolInput), "rm -rf build") {
		t.Fatalf("card tool = %q / %s", card.ToolName, card.ToolInput)
	}
	if card.PermissionMode != "default" || card.Cwd != sess.Meta().Cwd {
		t.Fatalf("card context = %+v", card)
	}
	if !strings.Contains(string(card.PermissionSuggestions), "addRules") {
		t.Fatalf("card suggestions = %s", card.PermissionSuggestions)
	}
	if card.ID == "" {
		t.Fatal("card has no ID")
	}
	if got := sessionActivity(t, env, id); got != session.ActivityNeedsYou {
		t.Fatalf("activity while pending = %q, want needs_you", got)
	}
	// A page reload reads the same pending card from the list.
	if again := listPermissions(t, env, id); len(again) != 1 || again[0].ID != card.ID {
		t.Fatalf("pending list after reload = %+v, want card %q", again, card.ID)
	}

	resp, data := env.req(t, http.MethodPost, "/api/permissions/"+card.ID, `{"decision":"allow"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("allow = %d (%s), want 204", resp.StatusCode, data)
	}
	res := awaitHook(t, ch)
	if res.status != http.StatusOK {
		t.Fatalf("hook response status = %d (%s), want 200", res.status, res.body)
	}
	want := `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`
	if strings.TrimSpace(res.body) != want {
		t.Fatalf("allow response = %s, want %s", strings.TrimSpace(res.body), want)
	}

	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("pending cards after allow = %+v, want none", cards)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityRunning {
		t.Fatalf("activity after allow = %q, want running", got)
	}

	// The card is answered, not unknown: a late duplicate decision is a conflict.
	resp, _ = env.req(t, http.MethodPost, "/api/permissions/"+card.ID, `{"decision":"deny"}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("second decision = %d, want 409", resp.StatusCode)
	}
}

// TestPermissionHookDenyReturnsTheDecisionAndMessage checks the deny shape:
// the TUI must not show its native prompt, so the response has to carry the
// decision and a message.
func TestPermissionHookDenyReturnsTheDecisionAndMessage(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	card := waitPermissionCards(t, env, sess.Meta().ID, 1)[0]
	resp, data := env.req(t, http.MethodPost, "/api/permissions/"+card.ID, `{"decision":"deny"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("deny = %d (%s), want 204", resp.StatusCode, data)
	}
	res := awaitHook(t, ch)
	if res.status != http.StatusOK {
		t.Fatalf("hook response status = %d (%s)", res.status, res.body)
	}
	var out struct {
		HookSpecificOutput struct {
			HookEventName string `json:"hookEventName"`
			Decision      struct {
				Behavior string `json:"behavior"`
				Message  string `json:"message"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(res.body), &out); err != nil {
		t.Fatalf("decode deny response %q: %v", res.body, err)
	}
	if out.HookSpecificOutput.HookEventName != "PermissionRequest" ||
		out.HookSpecificOutput.Decision.Behavior != "deny" {
		t.Fatalf("deny response = %s", res.body)
	}
	if out.HookSpecificOutput.Decision.Message == "" {
		t.Fatalf("deny response has no message: %s", res.body)
	}
	if got := sessionActivity(t, env, sess.Meta().ID); got != session.ActivityRunning {
		t.Fatalf("activity after deny = %q, want running", got)
	}
}

// TestPermissionHookTerminalFailsOpen checks 去终端处理: the page declines to
// decide, the hook answers with no decision so the native prompt appears, and
// the card is removed.
func TestPermissionHookTerminalFailsOpen(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	card := waitPermissionCards(t, env, id, 1)[0]
	resp, data := env.req(t, http.MethodPost, "/api/permissions/"+card.ID, `{"decision":"terminal"}`)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("terminal = %d (%s), want 204", resp.StatusCode, data)
	}
	res := awaitHook(t, ch)
	if res.status != http.StatusOK || strings.TrimSpace(res.body) != "{}" {
		t.Fatalf("terminal response = %d %q, want 200 {}", res.status, res.body)
	}
	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("pending cards after terminal = %+v", cards)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityRunning {
		t.Fatalf("activity after terminal = %q, want running", got)
	}
}

// TestPermissionHookTimeoutFailsOpen is the page-gone path: after the
// configurable timeout the hook answers {}, the card disappears and the Session
// leaves 需要你.
func TestPermissionHookTimeoutFailsOpen(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 80 * time.Millisecond
	id := sess.Meta().ID

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	waitPermissionCards(t, env, id, 1)
	res := awaitHook(t, ch)
	if res.status != http.StatusOK || strings.TrimSpace(res.body) != "{}" {
		t.Fatalf("timeout response = %d %q, want 200 {}", res.status, res.body)
	}
	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("expired cards still listed: %+v", cards)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityRunning {
		t.Fatalf("activity after timeout = %q, want running", got)
	}
	// An expired card is unknown, not answered.
	resp, _ := env.req(t, http.MethodPost, "/api/permissions/"+permissionCardID(
		sess.Meta().ClaudeSessionID, "Bash", json.RawMessage(`{"command":"rm -rf build"}`)), `{"decision":"allow"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("decision on an expired card = %d, want 404", resp.StatusCode)
	}
}

// TestPermissionHookVerifiesTheClaudeSessionID keeps another Conversation's
// hook from driving this Session's card.
func TestPermissionHookVerifiesTheClaudeSessionID(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	payload := permissionPayload(sess)
	payload["session_id"] = "some-other-conversation"
	resp, data := env.req(t, http.MethodPost, hookPath(sess), hookBody(t, payload))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("mismatched session_id = %d (%s), want 400", resp.StatusCode, data)
	}
	delete(payload, "session_id")
	resp, data = env.req(t, http.MethodPost, hookPath(sess), hookBody(t, payload))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing session_id = %d (%s), want 400", resp.StatusCode, data)
	}
	if cards := listPermissions(t, env, sess.Meta().ID); len(cards) != 0 {
		t.Fatalf("rejected hooks created cards: %+v", cards)
	}
}

// TestPermissionCardsDisambiguateIdenticalRequests checks the ID contract: the
// ID is a stable short hash of session + tool + input, and two identical cards
// that are pending at once get distinct IDs instead of colliding.
func TestPermissionCardsDisambiguateIdenticalRequests(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID
	body := hookBody(t, permissionPayload(sess))

	first := postHookAsync(t, env, hookPath(sess), body)
	waitPermissionCards(t, env, id, 1)
	second := postHookAsync(t, env, hookPath(sess), body)
	cards := waitPermissionCards(t, env, id, 2)
	if cards[0].ID == cards[1].ID {
		t.Fatalf("identical pending cards share ID %q", cards[0].ID)
	}
	if len(cards[0].ID) < 6 || len(cards[1].ID) < 6 {
		t.Fatalf("card IDs are not short hex: %q %q", cards[0].ID, cards[1].ID)
	}
	// The base ID is the stable hash; the second card carries a suffix.
	if !strings.HasPrefix(cards[1].ID, cards[0].ID) {
		t.Fatalf("disambiguated ID %q does not extend %q", cards[1].ID, cards[0].ID)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityNeedsYou {
		t.Fatalf("activity with two pending cards = %q, want needs_you", got)
	}

	// Resolving one of two must not clear 需要你.
	if resp, _ := env.req(t, http.MethodPost, "/api/permissions/"+cards[0].ID, `{"decision":"allow"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("first allow = %d", resp.StatusCode)
	}
	awaitHook(t, first)
	if got := sessionActivity(t, env, id); got != session.ActivityNeedsYou {
		t.Fatalf("activity after one of two = %q, want needs_you", got)
	}
	if resp, _ := env.req(t, http.MethodPost, "/api/permissions/"+cards[1].ID, `{"decision":"terminal"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("second terminal = %d", resp.StatusCode)
	}
	awaitHook(t, second)
	if got := sessionActivity(t, env, id); got != session.ActivityRunning {
		t.Fatalf("activity after both cards = %q, want running", got)
	}
}

// TestPermissionDecisionValidation covers the API boundary of the decision
// endpoint: bad decisions, unknown cards and the cookie auth.
func TestPermissionDecisionValidation(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	// Endpoints are behind the token cookie.
	unauth, _ := http.Get(env.srvURL + "/api/permissions?session=" + id)
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", unauth.StatusCode)
	}
	unauth, _ = http.Post(env.srvURL+"/api/permissions/x", "application/json", strings.NewReader(`{"decision":"allow"}`))
	unauth.Body.Close()
	if unauth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated decision = %d, want 401", unauth.StatusCode)
	}

	// Unknown session filter is 404.
	if resp, _ := env.req(t, http.MethodGet, "/api/permissions?session=missing", ""); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown session filter = %d, want 404", resp.StatusCode)
	}

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	card := waitPermissionCards(t, env, id, 1)[0]
	for _, body := range []string{`{"decision":"maybe"}`, `{"decision":""}`, `{}`, `not-json`} {
		resp, data := env.req(t, http.MethodPost, "/api/permissions/"+card.ID, body)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("decision body %q = %d (%s), want 400", body, resp.StatusCode, data)
		}
	}
	resp, _ := env.req(t, http.MethodPost, "/api/permissions/missing", `{"decision":"allow"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown card = %d, want 404", resp.StatusCode)
	}

	// The rejected decisions left the card pending; finish the hook cleanly.
	if resp, _ := env.req(t, http.MethodPost, "/api/permissions/"+card.ID, `{"decision":"terminal"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("terminal = %d", resp.StatusCode)
	}
	awaitHook(t, ch)
}

// TestPermissionEventsBroadcastTheCard checks the realtime path the page uses
// to show a card without polling: a permission frame carries the card and
// needs_you, and the resolution frame removes it everywhere.
func TestPermissionEventsBroadcastTheCard(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID
	conn := env.dialEvents(t, id)

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	var cardFrame permissionFrame
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read permission frame: %v", err)
	}
	if err := json.Unmarshal(data, &cardFrame); err != nil {
		t.Fatalf("decode permission frame %q: %v", data, err)
	}
	if cardFrame.Type != "permission" || cardFrame.SessionID != id ||
		cardFrame.Activity != session.ActivityNeedsYou || cardFrame.Card == nil {
		t.Fatalf("permission frame = %+v", cardFrame)
	}
	cardID := cardFrame.Card.ID
	if cardID == "" {
		t.Fatal("permission frame card has no ID")
	}

	if resp, _ := env.req(t, http.MethodPost, "/api/permissions/"+cardID, `{"decision":"allow"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("allow = %d", resp.StatusCode)
	}
	awaitHook(t, ch)

	var resolved permissionFrame
	_, data, err = conn.Read(ctx)
	if err != nil {
		t.Fatalf("read resolution frame: %v", err)
	}
	if err := json.Unmarshal(data, &resolved); err != nil {
		t.Fatalf("decode resolution frame %q: %v", data, err)
	}
	if resolved.Type != "permission_resolved" || resolved.CardID != cardID ||
		resolved.Decision != "allow" || resolved.Activity != session.ActivityRunning {
		t.Fatalf("resolution frame = %+v", resolved)
	}
}

// TestPermissionHandlerRejectsNonLoopback confirms the permission branch sits
// behind the same loopback rule as every other hook.
func TestPermissionHandlerRejectsNonLoopback(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	req := httptest.NewRequest(http.MethodPost, hookPath(sess), strings.NewReader(hookBody(t, permissionPayload(sess))))
	req.RemoteAddr = "100.64.0.1:5555"
	rec := httptest.NewRecorder()
	env.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback permission hook = %d, want 403", rec.Code)
	}
}

// TestPermissionResolutionKeepsDoneAfterStop is the Activity race: a Stop hook
// can finish the turn while the card still waits. Answering the card must not
// resurrect running over that done, even though the hook itself must still
// return the allow decision.
func TestPermissionResolutionKeepsDoneAfterStop(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	card := waitPermissionCards(t, env, id, 1)[0]

	stop := map[string]any{"hook_event_name": "Stop", "session_id": sess.Meta().ClaudeSessionID}
	if resp, data := env.req(t, http.MethodPost, hookPath(sess), hookBody(t, stop)); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("Stop hook = %d (%s), want 204", resp.StatusCode, data)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityDone {
		t.Fatalf("activity after Stop = %q, want done", got)
	}

	if resp, _ := env.req(t, http.MethodPost, "/api/permissions/"+card.ID, `{"decision":"allow"}`); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("allow = %d, want 204", resp.StatusCode)
	}
	res := awaitHook(t, ch)
	if res.status != http.StatusOK || !strings.Contains(res.body, `"behavior":"allow"`) {
		t.Fatalf("hook response = %d %q, want the allow decision", res.status, res.body)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityDone {
		t.Fatalf("activity after allow = %q, want done (Stop must not be clobbered)", got)
	}
}

// TestPermissionSessionEndCancelsPendingCards covers cleanup when the
// conversation ends: the waiting hook fails open, the card disappears and
// Activity stays done instead of bouncing back to running.
func TestPermissionSessionEndCancelsPendingCards(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	waitPermissionCards(t, env, id, 1)

	end := map[string]any{"hook_event_name": "SessionEnd", "session_id": sess.Meta().ClaudeSessionID, "reason": "exit"}
	if resp, data := env.req(t, http.MethodPost, hookPath(sess), hookBody(t, end)); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("SessionEnd hook = %d (%s), want 204", resp.StatusCode, data)
	}
	res := awaitHook(t, ch)
	if res.status != http.StatusOK || strings.TrimSpace(res.body) != "{}" {
		t.Fatalf("SessionEnd hook response = %d %q, want 200 {}", res.status, res.body)
	}
	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("pending cards after SessionEnd = %+v, want none", cards)
	}
	if got := sessionActivity(t, env, id); got != session.ActivityDone {
		t.Fatalf("activity after SessionEnd = %q, want done", got)
	}
}

// TestPermissionShutdownFailsOpen proves graceful shutdown does not wait for
// the 600-second hook timeout: every pending card is cancelled and its hook
// answers 200 {}.
func TestPermissionShutdownFailsOpen(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, permissionPayload(sess)))
	waitPermissionCards(t, env, id, 1)

	other := createHookSession(t, env)
	otherCh := postHookAsync(t, env, hookPath(other), hookBody(t, permissionPayload(other)))
	waitPermissionCards(t, env, other.Meta().ID, 1)

	if err := env.srv.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	for _, c := range []<-chan asyncHookResult{ch, otherCh} {
		res := awaitHook(t, c)
		if res.status != http.StatusOK || strings.TrimSpace(res.body) != "{}" {
			t.Fatalf("hook response after Shutdown = %d %q, want 200 {}", res.status, res.body)
		}
	}
	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("pending cards after Shutdown = %+v, want none", cards)
	}
}

// TestPermissionHookAskUserQuestionFailsOpen checks the interactive-tool
// exception: AskUserQuestion collects its answer through the TUI's own prompt,
// so a web allow/deny card would only hide the question behind a redundant
// approval and hold the TUI for the full 600-second timeout. The hook must
// answer "no decision" at once and leave no card behind.
func TestPermissionHookAskUserQuestionFailsOpen(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	env.srv.permissionTimeout = 5 * time.Second
	id := sess.Meta().ID

	payload := permissionPayload(sess)
	payload["tool_name"] = "AskUserQuestion"
	payload["tool_input"] = map[string]any{"questions": []map[string]any{{
		"question": "审查的固定基点用哪个？",
		"header":   "固定基点",
		"options":  []map[string]any{{"label": "0b637fd", "description": "整个 spec"}},
	}}}
	delete(payload, "permission_suggestions")

	ch := postHookAsync(t, env, hookPath(sess), hookBody(t, payload))
	select {
	case res := <-ch:
		if res.err != nil {
			t.Fatalf("hook request failed: %v", res.err)
		}
		if res.status != http.StatusOK || strings.TrimSpace(res.body) != "{}" {
			t.Fatalf("AskUserQuestion response = %d %q, want 200 {}", res.status, res.body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AskUserQuestion hook waited instead of failing open")
	}

	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("pending cards = %+v, want none", cards)
	}
	// The event still proves hooks are active; only the card is skipped.
	_, data := env.req(t, http.MethodGet, "/api/sessions", "")
	for _, info := range decodeList(t, data) {
		if info.ID == id && !info.HooksActive {
			t.Fatal("AskUserQuestion hook did not mark hooks active")
		}
	}
}

// TestPermissionRequestCancellationFailsOpen drives the handler in-process with
// a cancelable request context: cancelling while the card waits must fail the
// hook open and remove the card, not leave the registry holding a ghost.
func TestPermissionRequestCancellationFailsOpen(t *testing.T) {
	env := newTestEnv(t)
	sess := createHookSession(t, env)
	id := sess.Meta().ID

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, hookPath(sess), strings.NewReader(hookBody(t, permissionPayload(sess)))).WithContext(ctx)
	req.RemoteAddr = "127.0.0.1:5555"
	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		env.srv.Handler().ServeHTTP(rec, req)
		close(done)
	}()

	waitPermissionCards(t, env, id, 1)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled permission hook did not return")
	}
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "{}" {
		t.Fatalf("cancelled hook response = %d %q, want 200 {}", rec.Code, rec.Body.String())
	}
	if cards := listPermissions(t, env, id); len(cards) != 0 {
		t.Fatalf("pending cards after cancellation = %+v, want none", cards)
	}
}
