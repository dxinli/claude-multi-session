package server

import (
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/dxinli/claude-multi-session/internal/commands"
	cmsgit "github.com/dxinli/claude-multi-session/internal/git"
	"github.com/dxinli/claude-multi-session/internal/session"
)

// workspaceCwd resolves the managed Session's Working Directory for the
// read-only workspace panels. Observed Sessions have no route here: their view
// hides the right panel in the page.
func (s *Server) workspaceCwd(w http.ResponseWriter, r *http.Request) (string, bool) {
	sess, ok := s.mgr.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, session.ErrNotFound.Error())
		return "", false
	}
	cwd := strings.TrimSpace(sess.Meta().Cwd)
	if cwd == "" {
		writeError(w, http.StatusBadRequest, "会话没有工作目录")
		return "", false
	}
	return cwd, true
}

func (s *Server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	cwd, ok := s.workspaceCwd(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.git.Status(r.Context(), cwd))
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	cwd, ok := s.workspaceCwd(w, r)
	if !ok {
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "缺少 path")
		return
	}
	d, err := s.git.Diff(r.Context(), cwd, path)
	if errors.Is(err, cmsgit.ErrInvalidPath) {
		writeError(w, http.StatusBadRequest, cmsgit.ErrInvalidPath.Error())
		return
	}
	// A non-repository or an unreadable diff is still a panel state; the body
	// carries available=false and the reason.
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleGitLog(w http.ResponseWriter, r *http.Request) {
	cwd, ok := s.workspaceCwd(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	writeJSON(w, http.StatusOK, s.git.Log(r.Context(), cwd, limit))
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	cwd, ok := s.workspaceCwd(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.git.Files(r.Context(), cwd))
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	cwd, ok := s.workspaceCwd(w, r)
	if !ok {
		return
	}
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		writeError(w, http.StatusBadRequest, "缺少 path")
		return
	}
	f, err := s.git.ReadFile(r.Context(), cwd, path)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, f)
	case errors.Is(err, cmsgit.ErrInvalidPath):
		writeError(w, http.StatusBadRequest, cmsgit.ErrInvalidPath.Error())
	case errors.Is(err, cmsgit.ErrNotGitRepository):
		writeJSON(w, http.StatusOK, cmsgit.File{
			Path:   path,
			Reason: cmsgit.ErrNotGitRepository.Error(),
		})
	default:
		writeError(w, http.StatusNotFound, err.Error())
	}
}

func (s *Server) handleCommands(w http.ResponseWriter, r *http.Request) {
	cwd, ok := s.workspaceCwd(w, r)
	if !ok {
		return
	}
	home, _ := os.UserHomeDir()
	writeJSON(w, http.StatusOK, map[string]any{
		"commands": commands.Discover(cwd, home),
	})
}
