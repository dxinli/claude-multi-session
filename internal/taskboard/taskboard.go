// Package taskboard stores tasks, projects and their activity in SQLite.
//
// A Task is a work item inside a Project. It is deliberately independent of a
// GitHub issue and only optionally links to a Session.
package taskboard

import (
	"errors"
	"fmt"
	"time"
)

// Status is a Task's position on the board.
type Status string

const (
	StatusBacklog    Status = "backlog"
	StatusTodo       Status = "todo"
	StatusInProgress Status = "in_progress"
	StatusInReview   Status = "in_review"
	StatusBlocked    Status = "blocked"
	StatusDone       Status = "done"
	StatusCancelled  Status = "cancelled"
)

// Statuses is the board column order.
var Statuses = []Status{
	StatusBacklog,
	StatusTodo,
	StatusInProgress,
	StatusInReview,
	StatusBlocked,
	StatusDone,
	StatusCancelled,
}

// Valid reports whether s is one of the seven board statuses.
func (s Status) Valid() bool {
	switch s {
	case StatusBacklog, StatusTodo, StatusInProgress, StatusInReview, StatusBlocked, StatusDone, StatusCancelled:
		return true
	}
	return false
}

// Label returns the Chinese UI label.
func (s Status) Label() string {
	switch s {
	case StatusBacklog:
		return "待立项"
	case StatusTodo:
		return "等待认领"
	case StatusInProgress:
		return "处理中"
	case StatusInReview:
		return "等你确认"
	case StatusBlocked:
		return "遇到阻碍"
	case StatusDone:
		return "完成"
	case StatusCancelled:
		return "取消"
	}
	return string(s)
}

// Priority is a Task's priority chip.
type Priority string

const (
	PriorityNone   Priority = "none"
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
	PriorityUrgent Priority = "urgent"
)

// Valid reports whether p is a known priority.
func (p Priority) Valid() bool {
	switch p {
	case PriorityNone, PriorityLow, PriorityMedium, PriorityHigh, PriorityUrgent:
		return true
	}
	return false
}

// Rank orders priorities high to low. It is also used by the SQL ordering.
func (p Priority) Rank() int {
	switch p {
	case PriorityUrgent:
		return 4
	case PriorityHigh:
		return 3
	case PriorityMedium:
		return 2
	case PriorityLow:
		return 1
	}
	return 0
}

// Label returns the Chinese UI label.
func (p Priority) Label() string {
	switch p {
	case PriorityLow:
		return "低"
	case PriorityMedium:
		return "中"
	case PriorityHigh:
		return "高"
	case PriorityUrgent:
		return "紧急"
	}
	return "无"
}

// Activity kinds. Comments are activities too, so the detail timeline can be
// rendered from one ordered list.
const (
	ActivityCreated  = "created"
	ActivityStatus   = "status"
	ActivityPriority = "priority"
	ActivityAssignee = "assignee"
	ActivitySession  = "session"
	ActivityComment  = "comment"
)

// Project is a board project. NextNumber is internal and never leaves the API.
type Project struct {
	ID            string    `json:"id"`
	Key           string    `json:"key"`
	Name          string    `json:"name"`
	WorkspacePath string    `json:"workspacePath"`
	Readme        string    `json:"readme"`
	TaskCount     int       `json:"taskCount"`
	NextNumber    int       `json:"-"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// Task is one work item. ProjectName and ProjectKey are filled by list/get so
// an aggregate board can render a project badge without a second request.
type Task struct {
	ID           string     `json:"id"`
	Identifier   string     `json:"identifier"`
	ProjectID    string     `json:"projectId"`
	ProjectName  string     `json:"projectName,omitempty"`
	ProjectKey   string     `json:"projectKey,omitempty"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Status       Status     `json:"status"`
	Priority     Priority   `json:"priority"`
	Labels       []string   `json:"labels"`
	Assignee     string     `json:"assignee,omitempty"`
	StartDate    string     `json:"startDate,omitempty"`
	DueDate      string     `json:"dueDate,omitempty"`
	ParentID     string     `json:"parentId,omitempty"`
	BlockedBy    []string   `json:"blockedBy,omitempty"`
	Branch       string     `json:"branch,omitempty"`
	SessionID    string     `json:"sessionId,omitempty"`
	Version      int        `json:"version"`
	CommentCount int        `json:"commentCount"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	Activities   []Activity `json:"activities,omitempty"`
}

// Activity is one timeline entry on a Task.
type Activity struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"taskId"`
	Kind      string    `json:"kind"`
	Actor     string    `json:"actor,omitempty"`
	Body      string    `json:"body,omitempty"`
	FromValue string    `json:"fromValue,omitempty"`
	ToValue   string    `json:"toValue,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

// TaskFilter selects tasks for the board. Empty fields are ignored.
type TaskFilter struct {
	ProjectID string
	Query     string
	Status    string
	Priority  string
	Assignee  string
}

// ProjectInput is the create-project payload.
type ProjectInput struct {
	Name          string `json:"name"`
	Key           string `json:"key"`
	WorkspacePath string `json:"workspacePath"`
	Readme        string `json:"readme"`
}

// ProjectPatch carries optional project edits. A nil field is unchanged.
type ProjectPatch struct {
	Name          *string `json:"name"`
	WorkspacePath *string `json:"workspacePath"`
	Readme        *string `json:"readme"`
}

// TaskInput is the create-task payload.
type TaskInput struct {
	ProjectID   string   `json:"projectId"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      Status   `json:"status"`
	Priority    Priority `json:"priority"`
	Labels      []string `json:"labels"`
	Assignee    string   `json:"assignee"`
	StartDate   string   `json:"startDate"`
	DueDate     string   `json:"dueDate"`
	ParentID    string   `json:"parentId"`
	BlockedBy   []string `json:"blockedBy"`
	Branch      string   `json:"branch"`
	Actor       string   `json:"actor"`
}

// TaskPatch carries optional task edits. A nil field is unchanged.
type TaskPatch struct {
	Title       *string   `json:"title"`
	Description *string   `json:"description"`
	Status      *Status   `json:"status"`
	Priority    *Priority `json:"priority"`
	Labels      *[]string `json:"labels"`
	Assignee    *string   `json:"assignee"`
	StartDate   *string   `json:"startDate"`
	DueDate     *string   `json:"dueDate"`
	ParentID    *string   `json:"parentId"`
	BlockedBy   *[]string `json:"blockedBy"`
	Branch      *string   `json:"branch"`
}

// CommentInput is the comment payload.
type CommentInput struct {
	Actor string `json:"actor"`
	Body  string `json:"body"`
}

var (
	// ErrNotFound means no Project or Task has that ID.
	ErrNotFound = errors.New("任务看板记录不存在")
	// ErrProjectHasTasks blocks deleting a project that still owns tasks.
	ErrProjectHasTasks = errors.New("项目下还有任务")
	// ErrMissingVersion blocks PATCH requests without an optimistic version.
	ErrMissingVersion = errors.New("缺少 version")
)

// VersionConflict reports a stale Task update.
type VersionConflict struct {
	Expected int
	Actual   int
}

func (e *VersionConflict) Error() string {
	return fmt.Sprintf("任务已被其他窗口修改（期望版本 %d，实际版本 %d）", e.Expected, e.Actual)
}

// ValidationError is a user-facing 400.
type ValidationError struct {
	Msg string
}

func (e *ValidationError) Error() string { return e.Msg }

func invalid(format string, args ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, args...)}
}
