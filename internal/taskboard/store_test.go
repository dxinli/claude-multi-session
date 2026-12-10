package taskboard

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func newProject(t *testing.T, s *Store, name, key string) Project {
	t.Helper()
	p, err := s.CreateProject(context.Background(), ProjectInput{
		Name:          name,
		Key:           key,
		WorkspacePath: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	return p
}

func newTask(t *testing.T, s *Store, projectID, title string) Task {
	t.Helper()
	task, err := s.CreateTask(context.Background(), TaskInput{
		ProjectID: projectID,
		Title:     title,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	return task
}

func TestProjectAndTaskLifecycle(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "Claude Multi Session", "cms")
	if p.Key != "CMS" {
		t.Fatalf("key = %q, want CMS", p.Key)
	}
	if p.TaskCount != 0 {
		t.Fatalf("task count = %d, want 0", p.TaskCount)
	}

	first := newTask(t, s, p.ID, "第一个任务")
	second := newTask(t, s, p.ID, "第二个任务")
	if first.Identifier != "CMS-1" || second.Identifier != "CMS-2" {
		t.Fatalf("identifiers = %q, %q, want CMS-1, CMS-2", first.Identifier, second.Identifier)
	}
	if first.Status != StatusTodo || first.Priority != PriorityNone {
		t.Fatalf("defaults = %s/%s, want todo/none", first.Status, first.Priority)
	}
	if first.Version != 1 {
		t.Fatalf("version = %d, want 1", first.Version)
	}

	list, err := s.ListTasks(context.Background(), TaskFilter{ProjectID: p.ID})
	if err != nil {
		t.Fatalf("ListTasks: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list len = %d, want 2", len(list))
	}

	got, err := s.GetTask(context.Background(), first.ID)
	if err != nil {
		t.Fatalf("GetTask: %v", err)
	}
	if got.Title != "第一个任务" || got.ProjectKey != "CMS" || got.ProjectName != "Claude Multi Session" {
		t.Fatalf("task = %+v", got)
	}
	if len(got.Activities) != 1 || got.Activities[0].Kind != ActivityCreated {
		t.Fatalf("activities = %+v, want one created activity", got.Activities)
	}

	projects, err := s.ListProjects(context.Background())
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 1 || projects[0].TaskCount != 2 {
		t.Fatalf("projects = %+v, want one project with 2 tasks", projects)
	}
}

func TestProjectKeyAndWorkspaceValidation(t *testing.T) {
	s := newStore(t)
	if _, err := s.CreateProject(context.Background(), ProjectInput{
		Name:          "x",
		Key:           "CMS",
		WorkspacePath: "/definitely/not/here",
	}); err == nil {
		t.Fatal("expected invalid workspace error")
	}
	p := newProject(t, s, "x", "CMS")
	if _, err := s.CreateProject(context.Background(), ProjectInput{
		Name:          "y",
		Key:           "CMS",
		WorkspacePath: t.TempDir(),
	}); err == nil {
		t.Fatal("expected duplicate key error")
	} else if !strings.Contains(err.Error(), "前缀已存在") {
		t.Fatalf("error = %v, want duplicate key", err)
	}
	if p.Key != "CMS" {
		t.Fatalf("key = %q", p.Key)
	}
}

func TestUpdateTaskVersionConflict(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	task := newTask(t, s, p.ID, "任务")
	status := StatusInProgress
	updated, err := s.UpdateTask(context.Background(), task.ID, task.Version, TaskPatch{Status: &status})
	if err != nil {
		t.Fatalf("UpdateTask: %v", err)
	}
	if updated.Status != StatusInProgress || updated.Version != 2 {
		t.Fatalf("updated = %s/v%d, want in_progress/v2", updated.Status, updated.Version)
	}
	if _, err := s.UpdateTask(context.Background(), task.ID, task.Version, TaskPatch{Status: &status}); err == nil {
		t.Fatal("expected version conflict")
	} else {
		var conflict *VersionConflict
		if !errors.As(err, &conflict) {
			t.Fatalf("error = %T %v, want VersionConflict", err, err)
		}
		if conflict.Expected != 1 || conflict.Actual != 2 {
			t.Fatalf("conflict = %+v", conflict)
		}
	}
	got, err := s.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusInProgress {
		t.Fatalf("status after conflict = %s, want in_progress", got.Status)
	}
}

func TestMissingVersion(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	task := newTask(t, s, p.ID, "任务")
	title := "改标题"
	if _, err := s.UpdateTask(context.Background(), task.ID, 0, TaskPatch{Title: &title}); !errors.Is(err, ErrMissingVersion) {
		t.Fatalf("error = %v, want ErrMissingVersion", err)
	}
}

func TestParentAndBlockerValidation(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "a", "AAA")
	other := newProject(t, s, "b", "BBB")
	a1 := newTask(t, s, p.ID, "a1")
	a2 := newTask(t, s, p.ID, "a2")
	b1 := newTask(t, s, other.ID, "b1")

	parent := a1.ID
	updated, err := s.UpdateTask(context.Background(), a2.ID, a2.Version, TaskPatch{ParentID: &parent})
	if err != nil {
		t.Fatalf("set parent: %v", err)
	}
	if updated.ParentID != a1.ID {
		t.Fatalf("parent = %q", updated.ParentID)
	}

	// A1 -> A2 -> A1 is a parent cycle.
	parent = a2.ID
	if _, err := s.UpdateTask(context.Background(), a1.ID, a1.Version, TaskPatch{ParentID: &parent}); err == nil {
		t.Fatal("expected parent cycle error")
	}
	// A parent must be in the same project.
	otherParent := b1.ID
	if _, err := s.UpdateTask(context.Background(), a1.ID, a1.Version, TaskPatch{ParentID: &otherParent}); err == nil {
		t.Fatal("expected cross-project parent error")
	}

	blockedBy := []string{a1.ID}
	if _, err := s.UpdateTask(context.Background(), a2.ID, updated.Version, TaskPatch{BlockedBy: &blockedBy}); err != nil {
		t.Fatalf("set blocker: %v", err)
	}
	// A1 blocked by A2 and A2 blocked by A1 would be a cycle.
	blockedBy = []string{a2.ID}
	if _, err := s.UpdateTask(context.Background(), a1.ID, a1.Version, TaskPatch{BlockedBy: &blockedBy}); err == nil {
		t.Fatal("expected blocker cycle error")
	}
	// A blocker must be in the same project.
	blockedBy = []string{b1.ID}
	if _, err := s.UpdateTask(context.Background(), a1.ID, a1.Version, TaskPatch{BlockedBy: &blockedBy}); err == nil {
		t.Fatal("expected cross-project blocker error")
	}
	// Self-blocking is rejected.
	blockedBy = []string{a1.ID}
	if _, err := s.UpdateTask(context.Background(), a1.ID, a1.Version, TaskPatch{BlockedBy: &blockedBy}); err == nil {
		t.Fatal("expected self blocker error")
	}
}

func TestCommentsAndActivities(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	task := newTask(t, s, p.ID, "任务")
	activity, err := s.AddComment(context.Background(), task.ID, CommentInput{Body: "验证结果"})
	if err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	if activity.Kind != ActivityComment || activity.Body != "验证结果" || activity.Actor != "我" {
		t.Fatalf("activity = %+v", activity)
	}
	if _, err := s.AddComment(context.Background(), task.ID, CommentInput{Body: "  "}); err == nil {
		t.Fatal("expected empty comment error")
	}
	got, err := s.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CommentCount != 1 {
		t.Fatalf("comment count = %d, want 1", got.CommentCount)
	}
	if len(got.Activities) != 2 || got.Activities[1].Kind != ActivityComment {
		t.Fatalf("activities = %+v", got.Activities)
	}
}

func TestActivityOnStatusChange(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	task := newTask(t, s, p.ID, "任务")
	status := StatusInReview
	if _, err := s.UpdateTask(context.Background(), task.ID, task.Version, TaskPatch{Status: &status}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	var statusActivity *Activity
	for i := range got.Activities {
		if got.Activities[i].Kind == ActivityStatus {
			statusActivity = &got.Activities[i]
		}
	}
	if statusActivity == nil {
		t.Fatalf("activities = %+v, want a status activity", got.Activities)
	}
	if statusActivity.FromValue != string(StatusTodo) || statusActivity.ToValue != string(StatusInReview) {
		t.Fatalf("status activity = %+v", statusActivity)
	}
}

func TestFilters(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	first, err := s.CreateTask(context.Background(), TaskInput{
		ProjectID: p.ID,
		Title:     "搜索功能",
		Status:    StatusInProgress,
		Priority:  PriorityHigh,
		Labels:    []string{"web", "搜索"},
		Assignee:  "小明",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateTask(context.Background(), TaskInput{
		ProjectID: p.ID,
		Title:     "其他任务",
		Status:    StatusTodo,
		Priority:  PriorityLow,
	}); err != nil {
		t.Fatal(err)
	}

	cases := []TaskFilter{
		{ProjectID: p.ID, Query: "搜索"},
		{ProjectID: p.ID, Query: "TST-1"},
		{ProjectID: p.ID, Query: "web"},
		{ProjectID: p.ID, Query: "小明"},
		{ProjectID: p.ID, Status: string(StatusInProgress)},
		{ProjectID: p.ID, Priority: string(PriorityHigh)},
		{ProjectID: p.ID, Assignee: "小明"},
	}
	for _, f := range cases {
		tasks, err := s.ListTasks(context.Background(), f)
		if err != nil {
			t.Fatalf("ListTasks(%+v): %v", f, err)
		}
		if len(tasks) != 1 || tasks[0].ID != first.ID {
			t.Fatalf("ListTasks(%+v) = %+v, want only %s", f, tasks, first.Identifier)
		}
	}
}

func TestDeleteTaskThenProject(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	task := newTask(t, s, p.ID, "任务")
	if err := s.DeleteProject(context.Background(), p.ID); !errors.Is(err, ErrProjectHasTasks) {
		t.Fatalf("error = %v, want ErrProjectHasTasks", err)
	}
	if err := s.DeleteTask(context.Background(), task.ID); err != nil {
		t.Fatalf("DeleteTask: %v", err)
	}
	if err := s.DeleteTask(context.Background(), task.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
	if err := s.DeleteProject(context.Background(), p.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
}

func TestPersistenceAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.CreateProject(context.Background(), ProjectInput{
		Name:          "persist",
		Key:           "PRS",
		WorkspacePath: t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := s.CreateTask(context.Background(), TaskInput{ProjectID: p.ID, Title: "持久化"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	got, err := reopened.GetTask(context.Background(), task.ID)
	if err != nil {
		t.Fatalf("GetTask after reopen: %v", err)
	}
	if got.Title != "持久化" || got.Identifier != "PRS-1" {
		t.Fatalf("task after reopen = %+v", got)
	}
}

func TestTaskTitleRejectsNewline(t *testing.T) {
	s := newStore(t)
	p := newProject(t, s, "x", "TST")
	if _, err := s.CreateTask(context.Background(), TaskInput{
		ProjectID: p.ID,
		Title:     "第一行\n第二行",
	}); err == nil {
		t.Fatal("expected newline in title to be rejected")
	}
}
