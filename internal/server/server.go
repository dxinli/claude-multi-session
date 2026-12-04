// Package server provides the HTTP and WebSocket transport.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/dxinli/claude-multi-session/internal/config"
	"github.com/dxinli/claude-multi-session/internal/session"
)

const (
	cookieName   = "cms_token"
	cookieMaxAge = 30 * 24 * time.Hour
	maxBodyBytes = 1 << 20
)

// Server serves the embedded page, the HTTP API and Attach WebSockets.
type Server struct {
	cfg *config.Config
	mgr *session.Manager
	web fs.FS
	log *slog.Logger
	mux *http.ServeMux

	ln  net.Listener
	srv *http.Server
}

// New wires the routes.
func New(cfg *config.Config, mgr *session.Manager, web fs.FS, logger *slog.Logger) *Server {
	s := &Server{cfg: cfg, mgr: mgr, web: web, log: logger, mux: http.NewServeMux()}

	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	s.mux.Handle("GET /api/sessions", s.auth(http.HandlerFunc(s.handleListSessions)))
	s.mux.Handle("POST /api/sessions", s.auth(http.HandlerFunc(s.handleCreateSession)))
	s.mux.Handle("PATCH /api/sessions/{id}", s.auth(http.HandlerFunc(s.handleRenameSession)))
	s.mux.Handle("POST /api/sessions/{id}/restart", s.auth(http.HandlerFunc(s.handleRestartSession)))
	s.mux.Handle("DELETE /api/sessions/{id}", s.auth(http.HandlerFunc(s.handleCloseSession)))
	s.mux.Handle("GET /api/roots", s.auth(http.HandlerFunc(s.handleRoots)))
	s.mux.Handle("GET /api/ws", s.auth(http.HandlerFunc(s.handleWS)))
	s.mux.Handle("GET /", noCache(http.FileServer(http.FS(web))))
	return s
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
	if s.srv == nil {
		return nil
	}
	return s.srv.Shutdown(ctx)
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
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	var req createSessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	sess, err := s.mgr.Create(r.Context(), req.Name, strings.TrimSpace(req.Cwd))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sess.Info())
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

// writeManagerError maps Session errors to HTTP statuses: a missing Session is
// 404, a Session that cannot be restarted because it has not exited is a
// conflict (409), and every other manager error is a client mistake (400).
func writeManagerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, session.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, session.ErrNotExited):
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
