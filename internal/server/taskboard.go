package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/dxinli/claude-multi-session/internal/session"
	"github.com/dxinli/claude-multi-session/internal/taskboard"
)

// updateTaskRequest embeds TaskPatch so the JSON body stays flat: the client
// sends {"version": 3, "status": "done"}.
type updateTaskRequest struct {
	Version int `json:"version"`
	taskboard.TaskPatch
}

func (s *Server) taskStoreReady(w http.ResponseWriter) bool {
	if s.tasks == nil {
		writeError(w, http.StatusServiceUnavailable, "任务看板未初始化")
		return false
	}
	return true
}

func (s *Server) handleListTaskProjects(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	projects, err := s.tasks.ListProjects(r.Context())
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, projects)
}

func (s *Server) handleCreateTaskProject(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	var req taskboard.ProjectInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	project, err := s.tasks.CreateProject(r.Context(), req)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, project)
}

func (s *Server) handleGetTaskProject(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	project, err := s.tasks.GetProject(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (s *Server) handleUpdateTaskProject(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	var req taskboard.ProjectPatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	project, err := s.tasks.UpdateProject(r.Context(), r.PathValue("id"), req)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (s *Server) handleDeleteTaskProject(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	if err := s.tasks.DeleteProject(r.Context(), r.PathValue("id")); err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	q := r.URL.Query()
	filter := taskboard.TaskFilter{
		ProjectID: q.Get("project"),
		Query:     q.Get("q"),
		Status:    q.Get("status"),
		Priority:  q.Get("priority"),
		Assignee:  q.Get("assignee"),
	}
	tasks, err := s.tasks.ListTasks(r.Context(), filter)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	var req taskboard.TaskInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	task, err := s.tasks.CreateTask(r.Context(), req)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	task, err := s.tasks.GetTask(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	var req updateTaskRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	task, err := s.tasks.UpdateTask(r.Context(), r.PathValue("id"), req.Version, req.TaskPatch)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	if err := s.tasks.DeleteTask(r.Context(), r.PathValue("id")); err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleAddTaskComment(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	var req taskboard.CommentInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	activity, err := s.tasks.AddComment(r.Context(), r.PathValue("id"), req)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, activity)
}

type openTaskSessionResponse struct {
	Task    taskboard.Task `json:"task"`
	Session session.Info   `json:"session"`
	Action  string         `json:"action"` // created, focused or exited
}

// handleOpenTaskSession focuses the Linked Session, reports an exited one (the
// page offers Restart), or creates a Session in the Project's Working
// Directory. It never changes the Task Status.
func (s *Server) handleOpenTaskSession(w http.ResponseWriter, r *http.Request) {
	if !s.taskStoreReady(w) {
		return
	}
	s.openSessionMu.Lock()
	defer s.openSessionMu.Unlock()

	task, err := s.tasks.GetTask(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	if task.SessionID != "" {
		if sess, ok := s.mgr.Get(task.SessionID); ok {
			info := sess.Info()
			action := "focused"
			if info.State == session.StateExited {
				action = "exited"
			}
			writeJSON(w, http.StatusOK, openTaskSessionResponse{Task: task, Session: info, Action: action})
			return
		}
	}
	project, err := s.tasks.GetProject(r.Context(), task.ProjectID)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	name := sessionNameForTask(task.Identifier, task.Title)
	sess, err := s.mgr.CreateWithOptions(r.Context(), session.CreateOptions{
		Name: name,
		Cwd:  project.WorkspacePath,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	info := sess.Info()
	linked, err := s.tasks.LinkSession(r.Context(), task.ID, info.ID, info.Name)
	if err != nil {
		s.writeTaskboardError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, openTaskSessionResponse{Task: linked, Session: info, Action: "created"})
}

func (s *Server) writeTaskboardError(w http.ResponseWriter, err error) {
	var conflict *taskboard.VersionConflict
	var validation *taskboard.ValidationError
	switch {
	case errors.As(err, &conflict):
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":           "任务已被其他窗口修改",
			"code":            "VERSION_CONFLICT",
			"expectedVersion": conflict.Expected,
			"actualVersion":   conflict.Actual,
		})
	case errors.As(err, &validation):
		writeError(w, http.StatusBadRequest, validation.Error())
	case errors.Is(err, taskboard.ErrMissingVersion):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, taskboard.ErrProjectHasTasks):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, taskboard.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		s.log.Error("任务看板请求失败", "err", err)
		writeError(w, http.StatusInternalServerError, "任务看板内部错误")
	}
}

// sessionNameForTask builds a tmux-safe Session Name from a Task Identifier
// and title. tmux treats ':' and '.' as target separators, so they cannot
// appear in a Session Name.
func sessionNameForTask(identifier, title string) string {
	name := strings.TrimSpace(identifier + " " + title)
	name = strings.NewReplacer(":", "-", ".", "-", "\r", " ", "\n", " ", "\x00", "").Replace(name)
	name = strings.Join(strings.Fields(name), " ")
	return truncateRunes(name, 60)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
