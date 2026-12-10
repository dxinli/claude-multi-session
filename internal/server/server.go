// Package server provides the HTTP and WebSocket transport.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dxinli/claude-multi-session/internal/claude"
	"github.com/dxinli/claude-multi-session/internal/config"
	cmsgit "github.com/dxinli/claude-multi-session/internal/git"
	"github.com/dxinli/claude-multi-session/internal/hooks"
	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/taskboard"
	"github.com/dxinli/claude-multi-session/internal/terminal"
	"github.com/dxinli/claude-multi-session/internal/transcript"
)

const (
	cookieName   = "cms_token"
	cookieMaxAge = 30 * 24 * time.Hour
	maxBodyBytes = 1 << 20
	// maxInputBytes is the largest Prompt Box write accepted for the Attach
	// PTY, matching the WebSocket input frame limit (DESIGN §7).
	maxInputBytes = 64 * 1024
	// maxInputBodyBytes leaves room for base64 and JSON overhead around one
	// maxInputBytes payload.
	maxInputBodyBytes = 128 * 1024
	// maxHookBodyBytes caps a hook payload. Real events are a few KiB; the cap
	// keeps a misconfigured or hostile local caller from buffering the host.
	maxHookBodyBytes = 1 << 20
)

// Server serves the embedded page, the HTTP API and Attach WebSockets.
type Server struct {
	cfg *config.Config
	mgr *session.Manager
	// terminals owns plain shell Terminals. It is optional so existing tests
	// that only exercise Sessions can construct a Server without one.
	terminals *terminal.Manager
	// tasks owns the taskboard SQLite store.
	tasks *taskboard.Store
	web   fs.FS
	log   *slog.Logger
	mux   *http.ServeMux
	// openSessionMu serializes Open Session from a Task so two tabs cannot
	// start two Sessions for the same card.
	openSessionMu sync.Mutex
	// hub fans hook events out to the page's /api/events connections.
	hub *eventHub
	// permissions holds PermissionRequest cards waiting for a page decision.
	permissions *permissionRegistry
	// git answers the read-only workspace Git panels.
	git *cmsgit.Runner
	// permissionTimeout bounds how long the PermissionRequest hook blocks. The
	// production value is 600 seconds, matching the hook settings; tests shorten
	// it.
	permissionTimeout time.Duration

	ln  net.Listener
	srv *http.Server

	// updateMu serializes `claude update`: two runs at once would race over
	// the same install.
	updateMu sync.Mutex
}

// New wires the routes. The optional terminal manager enables the plain-shell
// Terminal API; callers that only need Sessions can omit it. The taskboard
// store is always opened from cfg.StateDir.
func New(cfg *config.Config, mgr *session.Manager, web fs.FS, logger *slog.Logger, terminals ...*terminal.Manager) (*Server, error) {
	tasks, err := taskboard.Open(cfg.StateDir)
	if err != nil {
		return nil, fmt.Errorf("初始化任务看板失败: %w", err)
	}
	s := &Server{
		cfg:               cfg,
		mgr:               mgr,
		tasks:             tasks,
		web:               web,
		log:               logger,
		mux:               http.NewServeMux(),
		hub:               newEventHub(),
		permissions:       newPermissionRegistry(),
		git:               &cmsgit.Runner{},
		permissionTimeout: defaultPermissionTimeout,
	}
	if len(terminals) > 0 {
		s.terminals = terminals[0]
	}

	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	// Hook callbacks authenticate with the per-session token in the path, not
	// the browser cookie, so they are not behind s.auth.
	s.mux.HandleFunc("POST /api/hooks/{session}/{token}", s.handleHook)
	s.mux.Handle("GET /api/sessions", s.auth(http.HandlerFunc(s.handleListSessions)))
	s.mux.Handle("POST /api/sessions", s.auth(http.HandlerFunc(s.handleCreateSession)))
	s.mux.Handle("PATCH /api/sessions/{id}", s.auth(http.HandlerFunc(s.handleRenameSession)))
	s.mux.Handle("POST /api/sessions/{id}/restart", s.auth(http.HandlerFunc(s.handleRestartSession)))
	s.mux.Handle("DELETE /api/sessions/{id}", s.auth(http.HandlerFunc(s.handleCloseSession)))
	s.mux.Handle("GET /api/closed", s.auth(http.HandlerFunc(s.handleListClosed)))
	s.mux.Handle("POST /api/closed/{id}/reopen", s.auth(http.HandlerFunc(s.handleReopenClosed)))
	s.mux.Handle("DELETE /api/closed/{id}", s.auth(http.HandlerFunc(s.handleDeleteClosed)))
	s.mux.Handle("GET /api/sessions/{id}/timeline", s.auth(http.HandlerFunc(s.handleTimeline)))
	s.mux.Handle("GET /api/sessions/{id}/images", s.auth(http.HandlerFunc(s.handleImages)))
	s.mux.Handle("GET /api/sessions/{id}/images/{imageID}", s.auth(http.HandlerFunc(s.handleImage)))
	s.mux.Handle("GET /api/sessions/{id}/git", s.auth(http.HandlerFunc(s.handleGitStatus)))
	s.mux.Handle("GET /api/sessions/{id}/git/diff", s.auth(http.HandlerFunc(s.handleGitDiff)))
	s.mux.Handle("GET /api/sessions/{id}/git/log", s.auth(http.HandlerFunc(s.handleGitLog)))
	s.mux.Handle("GET /api/sessions/{id}/files", s.auth(http.HandlerFunc(s.handleFiles)))
	s.mux.Handle("GET /api/sessions/{id}/file", s.auth(http.HandlerFunc(s.handleFile)))
	s.mux.Handle("GET /api/sessions/{id}/commands", s.auth(http.HandlerFunc(s.handleCommands)))
	s.mux.Handle("POST /api/sessions/{id}/input", s.auth(http.HandlerFunc(s.handleInput)))
	s.mux.Handle("POST /api/sessions/{id}/uploads", s.auth(http.HandlerFunc(s.handleUpload)))
	s.mux.Handle("GET /api/permissions", s.auth(http.HandlerFunc(s.handleListPermissions)))
	s.mux.Handle("POST /api/permissions/{id}", s.auth(http.HandlerFunc(s.handlePermissionDecision)))
	s.mux.Handle("GET /api/roots", s.auth(http.HandlerFunc(s.handleRoots)))
	s.mux.Handle("GET /api/fs", s.auth(http.HandlerFunc(s.handleFS)))
	s.mux.Handle("GET /api/claude", s.auth(http.HandlerFunc(s.handleClaudeInfo)))
	s.mux.Handle("POST /api/claude/update", s.auth(http.HandlerFunc(s.handleClaudeUpdate)))
	s.mux.Handle("GET /api/ws", s.auth(http.HandlerFunc(s.handleWS)))
	s.mux.Handle("GET /api/events", s.auth(http.HandlerFunc(s.handleEvents)))
	if s.terminals != nil {
		s.mux.Handle("GET /api/terminals", s.auth(http.HandlerFunc(s.handleListTerminals)))
		s.mux.Handle("POST /api/terminals", s.auth(http.HandlerFunc(s.handleCreateTerminal)))
		s.mux.Handle("DELETE /api/terminals/{id}", s.auth(http.HandlerFunc(s.handleDeleteTerminal)))
		s.mux.Handle("POST /api/terminals/{id}/input", s.auth(http.HandlerFunc(s.handleTerminalInput)))
		s.mux.Handle("GET /api/terminals/{id}/ws", s.auth(http.HandlerFunc(s.handleTerminalWS)))
	}
	s.mux.Handle("GET /api/taskboard/projects", s.auth(http.HandlerFunc(s.handleListTaskProjects)))
	s.mux.Handle("POST /api/taskboard/projects", s.auth(http.HandlerFunc(s.handleCreateTaskProject)))
	s.mux.Handle("GET /api/taskboard/projects/{id}", s.auth(http.HandlerFunc(s.handleGetTaskProject)))
	s.mux.Handle("PATCH /api/taskboard/projects/{id}", s.auth(http.HandlerFunc(s.handleUpdateTaskProject)))
	s.mux.Handle("DELETE /api/taskboard/projects/{id}", s.auth(http.HandlerFunc(s.handleDeleteTaskProject)))
	s.mux.Handle("GET /api/taskboard/tasks", s.auth(http.HandlerFunc(s.handleListTasks)))
	s.mux.Handle("POST /api/taskboard/tasks", s.auth(http.HandlerFunc(s.handleCreateTask)))
	s.mux.Handle("GET /api/taskboard/tasks/{id}", s.auth(http.HandlerFunc(s.handleGetTask)))
	s.mux.Handle("PATCH /api/taskboard/tasks/{id}", s.auth(http.HandlerFunc(s.handleUpdateTask)))
	s.mux.Handle("DELETE /api/taskboard/tasks/{id}", s.auth(http.HandlerFunc(s.handleDeleteTask)))
	s.mux.Handle("POST /api/taskboard/tasks/{id}/comments", s.auth(http.HandlerFunc(s.handleAddTaskComment)))
	s.mux.Handle("POST /api/taskboard/tasks/{id}/open-session", s.auth(http.HandlerFunc(s.handleOpenTaskSession)))
	s.mux.Handle("GET /", noCache(http.FileServer(http.FS(web))))
	return s, nil
}

// Handler returns the route table, for tests that run the server in-process.
func (s *Server) Handler() http.Handler { return s.mux }

// Listen binds addr. On EADDRINUSE it returns a *PortInUseError with the
// platform-specific checks.
func (s *Server) Listen(addr string) error {
	ln, err := Listen(addr)
	if err != nil {
		return err
	}
	s.ln = ln
	return nil
}

// Addr returns the bound address.
func (s *Server) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Serve runs the HTTP server until Shutdown.
func (s *Server) Serve() error {
	if s.ln == nil {
		return errors.New("尚未 Listen")
	}
	s.srv = &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := s.srv.Serve(s.ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Shutdown stops accepting connections and closes them.
func (s *Server) Shutdown(ctx context.Context) error {
	// Pending PermissionRequest hooks must not keep Shutdown waiting for their
	// 600-second timeout: fail them open so Claude shows the native prompt.
	s.permissions.cancelAll()
	var err error
	if s.srv != nil {
		err = s.srv.Shutdown(ctx)
	}
	if s.tasks != nil {
		if closeErr := s.tasks.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	return err
}

// auth requires the token cookie on every /api route except login.
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "未登录")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorized(r *http.Request) bool {
	c, err := r.Cookie(cookieName)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(s.cfg.Token)) == 1
}

type loginRequest struct {
	Token string `json:"token"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.cfg.Token)) != 1 {
		// Slow down brute force attempts.
		time.Sleep(300 * time.Millisecond)
		writeError(w, http.StatusUnauthorized, "token 不正确")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     cookieName,
		Value:    s.cfg.Token,
		Path:     "/",
		MaxAge:   int(cookieMaxAge / time.Second),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.List())
}

type createSessionRequest struct {
	Name           string `json:"name"`
	Cwd            string `json:"cwd"`
	PermissionMode string `json:"permissionMode"`
	Model          string `json:"model"`
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req createSessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	sess, err := s.mgr.CreateWithOptions(r.Context(), session.CreateOptions{
		Name:           req.Name,
		Cwd:            strings.TrimSpace(req.Cwd),
		PermissionMode: req.PermissionMode,
		Model:          req.Model,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sess.Info())
}

// handleListClosed returns the Sessions the user explicitly closed within the
// retention window, newest first. Closing kills tmux; the record is enough to
// resume the conversation or start a new one.
func (s *Server) handleListClosed(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.mgr.Closed())
}

// handleReopenClosed creates a new Managed Session from a closed record.
func (s *Server) handleReopenClosed(w http.ResponseWriter, r *http.Request) {
	sess, err := s.mgr.ReopenClosed(r.Context(), r.PathValue("id"))
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sess.Info())
}

// handleDeleteClosed forgets a closed record.
func (s *Server) handleDeleteClosed(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.DeleteClosed(r.PathValue("id")); err != nil {
		writeManagerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type renameSessionRequest struct {
	Name string `json:"name"`
}

func (s *Server) handleRenameSession(w http.ResponseWriter, r *http.Request) {
	var req renameSessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	id := r.PathValue("id")
	if err := s.mgr.Rename(id, req.Name); err != nil {
		writeManagerError(w, err)
		return
	}
	sess, ok := s.mgr.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess.Info())
}

// restartSessionRequest: resume omitted means true, so the plain restart button
// continues the conversation.
type restartSessionRequest struct {
	Resume *bool `json:"resume"`
}

func (s *Server) handleRestartSession(w http.ResponseWriter, r *http.Request) {
	resume := true
	if r.ContentLength != 0 {
		var req restartSessionRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "请求格式错误")
			return
		}
		if req.Resume != nil {
			resume = *req.Resume
		}
	}
	id := r.PathValue("id")
	if err := s.mgr.Restart(r.Context(), id, resume); err != nil {
		writeManagerError(w, err)
		return
	}
	sess, ok := s.mgr.Get(id)
	if !ok {
		writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
		return
	}
	writeJSON(w, http.StatusOK, sess.Info())
}

func (s *Server) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	if err := s.mgr.Close(r.Context(), r.PathValue("id")); err != nil {
		writeManagerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTimeline returns one page of the Session's Transcript view model.
// limit defaults to 100 and is clamped to 500; before is the byte-offset cursor
// returned with the previous page.
func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	limit, before, ok := timelinePage(w, r)
	if !ok {
		return
	}
	tl, err := s.mgr.Timeline(r.PathValue("id"), limit, before)
	if err != nil {
		writeManagerError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tl)
}

// handleHook accepts one Claude Code hook callback. It is outside the cookie
// auth on purpose: the per-session token in the path is the credential, and the
// caller must be on loopback. It records the event and answers 204 immediately
// so a hook can never stall the TUI.
func (s *Server) handleHook(w http.ResponseWriter, r *http.Request) {
	if !loopbackRemote(r.RemoteAddr) {
		writeError(w, http.StatusForbidden, "hook 只接受本机请求")
		return
	}
	sess, ok := s.mgr.Get(r.PathValue("session"))
	if !ok {
		writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
		return
	}
	want := sess.Meta().HookToken
	if want == "" || subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(want)) != 1 {
		writeError(w, http.StatusUnauthorized, "hook token 无效")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHookBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "hook payload 过大")
			return
		}
		writeError(w, http.StatusBadRequest, "读取 hook payload 失败")
		return
	}
	ev, err := hooks.Parse(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "hook payload 无效: "+err.Error())
		return
	}
	if ev.Kind == "PermissionRequest" {
		s.handlePermissionRequest(w, r, sess, ev)
		return
	}
	if ev.Kind == "SessionEnd" {
		// The conversation is over: pending cards must not outlive it, and
		// their hooks fail open before ApplyHook sets 完成.
		s.permissions.cancelSession(sess.Meta().ID)
	}
	// /clear makes Claude Code continue under a new Session ID and transcript
	// while this pane, hook endpoint and token stay the same. Adopt the new ID
	// so Timeline, the context meter and a later resume follow the conversation
	// the user is actually in instead of the one that was cleared.
	if ev.Kind == "SessionStart" && ev.Source == "clear" && ev.SessionID != "" {
		if old := sess.Meta().ClaudeSessionID; ev.SessionID != old {
			if err := s.mgr.RebindClaudeSession(sess.Meta().ID, ev.SessionID); err != nil {
				s.log.Warn("重绑 /clear 后的 Claude Session ID 失败",
					"session", sess.Meta().ID, "claudeSession", ev.SessionID, "err", err)
			}
		}
	}
	activity := sess.ApplyHook(ev)
	s.broadcastHook(r.PathValue("session"), ev, activity)
	w.WriteHeader(http.StatusNoContent)
}

// handlePermissionRequest blocks the PermissionRequest hook until the page
// decides or the timeout fires. allow/deny answer the hook so the TUI does not
// show its native prompt; terminal, timeout and cancellation answer with no
// decision, which is the fail-open fallback (ADR-0006).
func (s *Server) handlePermissionRequest(w http.ResponseWriter, r *http.Request, sess *session.Session, ev hooks.Event) {
	meta := sess.Meta()
	// PermissionRequest carries no tool_use_id, so bind it to this Session's
	// Conversation explicitly. A hook from another Conversation must not create
	// a card here.
	if meta.ClaudeSessionID == "" || ev.SessionID != meta.ClaudeSessionID {
		writeError(w, http.StatusBadRequest, "hook payload 的 session_id 与托管会话不一致")
		return
	}
	// Mark hooks active without letting the event's own kind change Activity;
	// the card is what drives 需要你.
	sess.MarkHooksActive()

	// AskUserQuestion is answered by choosing an option in the TUI's own prompt;
	// the hook can only allow or deny the tool. A card would hide the question
	// behind a redundant approval and hold the TUI until the 600-second timeout.
	// Answer "no decision" at once so the TUI shows the prompt.
	if ev.ToolName == "AskUserQuestion" {
		writeJSON(w, http.StatusOK, struct{}{})
		return
	}

	pending := s.permissions.add(cardFromEvent(meta.ID, ev), s.permissionTimeout)
	sess.SetActivity(session.ActivityNeedsYou)
	s.broadcastPermission(meta.ID, pending.card, session.ActivityNeedsYou)

	decision := pending.await(r.Context(), s.permissionTimeout)
	if decision == decisionTimeout || decision == decisionCancel {
		decision = s.permissions.settle(pending, decision)
	}

	activity := s.settlePermissionActivity(sess, meta.ID)
	s.broadcastPermissionResolved(meta.ID, pending.card.ID, decision, activity)

	switch decision {
	case decisionAllow:
		writeJSON(w, http.StatusOK, allowHookResponse())
	case decisionDeny:
		writeJSON(w, http.StatusOK, denyHookResponse("已在网页拒绝该工具调用"))
	default:
		// terminal, timeout, cancel: no decision, so the TUI falls back to its
		// native prompt. An empty object is the documented "no decision" body.
		writeJSON(w, http.StatusOK, struct{}{})
	}
}

// settlePermissionActivity restores the Session's Activity after a permission
// hook resolves. 需要你 lasts while another card is still waiting; otherwise the
// turn returns to running. A concurrent Stop/SessionEnd (done) or an exited
// pane wins over that default: it must not be resurrected to running.
func (s *Server) settlePermissionActivity(sess *session.Session, sessionID string) session.Activity {
	if s.permissions.count(sessionID) > 0 {
		sess.SetActivity(session.ActivityNeedsYou)
		return session.ActivityNeedsYou
	}
	if current := sess.Activity(); current == session.ActivityDone || sess.Info().State == session.StateExited {
		return current
	}
	sess.SetActivity(session.ActivityRunning)
	return session.ActivityRunning
}

// handleListPermissions returns the pending approval cards, so a reloaded page
// or a second client still sees a waiting card. ?session limits it to one
// managed Session.
func (s *Server) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	sessionID := r.URL.Query().Get("session")
	if sessionID != "" {
		if _, ok := s.mgr.Get(sessionID); !ok {
			writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Cards []PermissionCard `json:"cards"`
	}{Cards: s.permissions.list(sessionID)})
}

type permissionDecisionRequest struct {
	Decision string `json:"decision"`
}

// handlePermissionDecision records the page's answer and wakes the blocked
// hook. The card ID is the one the permission event or list carried.
func (s *Server) handlePermissionDecision(w http.ResponseWriter, r *http.Request) {
	var req permissionDecisionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	_, err := s.permissions.resolve(r.PathValue("id"), req.Decision)
	switch {
	case errors.Is(err, errPermissionBadDecision):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, errPermissionNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errPermissionAnswered):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// loopbackRemote reports whether the TCP peer is the local host. The page
// listener is 0.0.0.0, so this is what keeps tailnet clients away from the hook
// endpoint even if they learn a token.
func loopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// timelinePage parses the shared limit/before query used by the managed
// Timeline endpoint. It writes the client error itself.
func timelinePage(w http.ResponseWriter, r *http.Request) (limit int, before int64, ok bool) {
	limit = transcript.DefaultLimit
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "limit 必须是正整数")
			return 0, 0, false
		}
		limit = n
	}
	before = 0
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "before 必须是非负字节偏移")
			return 0, 0, false
		}
		before = n
	}
	return limit, before, true
}

type inputRequest struct {
	Data string `json:"data"`
}

// handleInput writes Prompt Box bytes to the Attach PTY. It is the HTTP twin of
// the WebSocket input frame, so the page can send a prompt without opening the
// terminal pane.
func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.mgr.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
		return
	}
	s.writeAttachInput(w, r, sess)
}

// writeAttachInput is the shared Prompt Box input path for Sessions and
// Terminals: base64 bytes go to the Attach PTY.
func (s *Server) writeAttachInput(w http.ResponseWriter, r *http.Request, target attachTarget) {
	var req inputRequest
	body := http.MaxBytesReader(w, r.Body, maxInputBodyBytes)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "输入过大")
			return
		}
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	data, err := base64.StdEncoding.DecodeString(req.Data)
	if err != nil {
		writeError(w, http.StatusBadRequest, "data 必须是 base64")
		return
	}
	if len(data) == 0 {
		writeError(w, http.StatusBadRequest, "输入为空")
		return
	}
	if len(data) > maxInputBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "输入过大")
		return
	}
	if err := target.WriteInput(data); err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// rootsResponse lists the configured roots that still exist, as candidates for
// the Working Directory picker. Any directory remains allowed; roots are only
// a convenience (DESIGN §11).
type rootsResponse struct {
	Roots []string `json:"roots"`
}

func (s *Server) handleRoots(w http.ResponseWriter, r *http.Request) {
	roots := make([]string, 0, len(s.cfg.Roots))
	for _, root := range s.cfg.Roots {
		if st, err := os.Stat(root); err == nil && st.IsDir() {
			roots = append(roots, root)
		}
	}
	writeJSON(w, http.StatusOK, rootsResponse{Roots: roots})
}

// claudeInfoResponse is the page's view of the installed claude CLI. An error
// reporting why the version is unavailable is returned alongside HTTP 200:
// the version is informational, and failing the whole page load over it would
// be worse than showing "版本未知".
type claudeInfoResponse struct {
	Version string `json:"version"`
	Path    string `json:"path"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) handleClaudeInfo(w http.ResponseWriter, r *http.Request) {
	path, err := s.claudePath()
	if err != nil {
		writeJSON(w, http.StatusOK, claudeInfoResponse{Error: err.Error()})
		return
	}
	version, err := claude.Version(r.Context(), path)
	if err != nil {
		s.log.Error("查询 claude 版本失败", "path", path, "err", err)
		writeJSON(w, http.StatusOK, claudeInfoResponse{Path: path, Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, claudeInfoResponse{Version: version, Path: path})
}

// claudeUpdateResponse carries the CLI's own output on success and on failure,
// so the page can show what happened instead of spinning. Version is the
// version installed after a successful update.
type claudeUpdateResponse struct {
	Output  string `json:"output"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func (s *Server) handleClaudeUpdate(w http.ResponseWriter, r *http.Request) {
	path, err := s.claudePath()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, claudeUpdateResponse{Error: err.Error()})
		return
	}
	if !s.updateMu.TryLock() {
		writeJSON(w, http.StatusConflict, claudeUpdateResponse{Error: "已有更新正在进行"})
		return
	}
	defer s.updateMu.Unlock()

	output, err := claude.Update(r.Context(), path)
	resp := claudeUpdateResponse{Output: output}
	if err != nil {
		s.log.Error("claude update 失败", "path", path, "err", err)
		resp.Error = err.Error()
		writeJSON(w, http.StatusInternalServerError, resp)
		return
	}
	// Re-read the version so the page shows the one now installed. Running
	// Sessions keep the old one until they restart.
	if version, verr := claude.Version(r.Context(), path); verr == nil {
		resp.Version = version
	} else {
		s.log.Error("更新后查询 claude 版本失败", "path", path, "err", verr)
	}
	writeJSON(w, http.StatusOK, resp)
}

// claudePath returns the configured claude executable, resolving it on demand
// when the configuration does not have one yet.
func (s *Server) claudePath() (string, error) {
	if s.cfg.ClaudePath != "" {
		return s.cfg.ClaudePath, nil
	}
	return claude.ResolvePath("")
}

// writeManagerError maps Session errors to HTTP statuses: a missing Session is
// 404, a Session that cannot be restarted because it has not exited or whose
// Claude Session ID is already in use is a conflict (409), and every other
// manager error is a client mistake (400).
func writeManagerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrClosedNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, session.ErrNotExited), errors.Is(err, session.ErrClaudeSessionInUse):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// noCache stops browsers from serving stale pages from the disk cache after an
// upgrade of the binary.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type errorBody struct {
	Error string `json:"error"`
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, errorBody{Error: msg})
}
