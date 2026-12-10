package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/dxinli/claude-multi-session/internal/terminal"
)

type createTerminalRequest struct {
	Name string `json:"name"`
	Cwd  string `json:"cwd"`
}

// handleListTerminals returns plain shell Terminals, oldest first.
func (s *Server) handleListTerminals(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.terminals.List())
}

// handleCreateTerminal starts a shell in the requested Working Directory. The
// name follows the same unique-suffix rule as Sessions.
func (s *Server) handleCreateTerminal(w http.ResponseWriter, r *http.Request) {
	var req createTerminalRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	cwd := req.Cwd
	if cwd == "" && len(s.cfg.Roots) > 0 {
		cwd = s.cfg.Roots[0]
	}
	term, err := s.terminals.Create(r.Context(), req.Name, cwd)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, term.Info())
}

// handleDeleteTerminal kills the shell and forgets the Terminal.
func (s *Server) handleDeleteTerminal(w http.ResponseWriter, r *http.Request) {
	if err := s.terminals.Close(r.Context(), r.PathValue("id")); err != nil {
		if errors.Is(err, terminal.ErrNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTerminalInput is the shell's Prompt Box twin. The first Terminal UI
// renders xterm directly, but the endpoint keeps the two attach surfaces alike.
func (s *Server) handleTerminalInput(w http.ResponseWriter, r *http.Request) {
	term, ok := s.terminals.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, terminal.ErrNotFound.Error())
		return
	}
	s.writeAttachInput(w, r, term)
}

// handleTerminalWS upgrades one shell Attach. It uses the same replay/live
// protocol as a Claude Session.
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	term, ok := s.terminals.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, terminal.ErrNotFound.Error())
		return
	}
	s.serveAttach(w, r, term)
}
