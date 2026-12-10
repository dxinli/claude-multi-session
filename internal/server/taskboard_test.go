package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func createBoardProject(t *testing.T, env *testEnv, name, key, workspace string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"name":          name,
		"key":           key,
		"workspacePath": workspace,
	})
	resp, data := env.req(t, http.MethodPost, "/api/taskboard/projects", string(body))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create project = %d: %s", resp.StatusCode, data)
	}
	var project map[string]any
	if err := json.Unmarshal(data, &project); err != nil {
		t.Fatal(err)
	}
	return project
}

func createBoardTask(t *testing.T, env *testEnv, projectID, title string) map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{
		"projectId": projectID,
		"title":     title,
		"status":    "todo",
		"priority":  "high",
	})
	resp, data := env.req(t, http.MethodPost, "/api/taskboard/tasks", string(body))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create task = %d: %s", resp.StatusCode, data)
	}
	var task map[string]any
	if err := json.Unmarshal(data, &task); err != nil {
		t.Fatal(err)
	}
	return task
}

func TestTaskboardAPI(t *testing.T) {
	env := newTestEnv(t)
	project := createBoardProject(t, env, "看板项目", "BOR", t.TempDir())
	projectID, _ := project["id"].(string)
	if projectID == "" {
		t.Fatalf("project = %+v", project)
	}
	task := createBoardTask(t, env, projectID, "第一条任务")
	taskID, _ := task["id"].(string)
	if task["identifier"] != "BOR-1" {
		t.Fatalf("identifier = %v, want BOR-1", task["identifier"])
	}
	if task["version"] != float64(1) {
		t.Fatalf("version = %v, want 1", task["version"])
	}

	resp, data := env.req(t, http.MethodGet, "/api/taskboard/tasks?project="+projectID, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list tasks = %d: %s", resp.StatusCode, data)
	}
	var list []map[string]any
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["id"] != taskID {
		t.Fatalf("list = %+v", list)
	}

	body, _ := json.Marshal(map[string]any{"version": 1, "status": "in_progress"})
	resp, data = env.req(t, http.MethodPatch, "/api/taskboard/tasks/"+taskID, string(body))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch task = %d: %s", resp.StatusCode, data)
	}
	var updated map[string]any
	if err := json.Unmarshal(data, &updated); err != nil {
		t.Fatal(err)
	}
	if updated["status"] != "in_progress" || updated["version"] != float64(2) {
		t.Fatalf("updated = %+v", updated)
	}

	// The same stale version must fail with details, not overwrite.
	resp, data = env.req(t, http.MethodPatch, "/api/taskboard/tasks/"+taskID, string(body))
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale patch = %d: %s", resp.StatusCode, data)
	}
	var conflict map[string]any
	if err := json.Unmarshal(data, &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict["code"] != "VERSION_CONFLICT" ||
		conflict["expectedVersion"] != float64(1) || conflict["actualVersion"] != float64(2) {
		t.Fatalf("conflict = %+v", conflict)
	}

	// A comment appears in the detail timeline and increments the comment count.
	comment, _ := json.Marshal(map[string]string{"body": "验证结果"})
	resp, data = env.req(t, http.MethodPost, "/api/taskboard/tasks/"+taskID+"/comments", string(comment))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("comment = %d: %s", resp.StatusCode, data)
	}
	resp, data = env.req(t, http.MethodGet, "/api/taskboard/tasks/"+taskID, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get task = %d: %s", resp.StatusCode, data)
	}
	var detail map[string]any
	if err := json.Unmarshal(data, &detail); err != nil {
		t.Fatal(err)
	}
	if detail["commentCount"] != float64(1) {
		t.Fatalf("commentCount = %v, want 1", detail["commentCount"])
	}
	activities, _ := detail["activities"].([]any)
	if len(activities) < 2 {
		t.Fatalf("activities = %+v, want created + comment", activities)
	}

	// A project with tasks cannot be deleted.
	resp, _ = env.req(t, http.MethodDelete, "/api/taskboard/projects/"+projectID, "")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("delete non-empty project = %d, want 409", resp.StatusCode)
	}
	resp, _ = env.req(t, http.MethodDelete, "/api/taskboard/tasks/"+taskID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete task = %d", resp.StatusCode)
	}
	resp, _ = env.req(t, http.MethodDelete, "/api/taskboard/projects/"+projectID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete empty project = %d", resp.StatusCode)
	}
}

func TestTaskboardValidation(t *testing.T) {
	env := newTestEnv(t)
	project := createBoardProject(t, env, "看板项目", "VAL", t.TempDir())
	projectID := project["id"].(string)

	bad, _ := json.Marshal(map[string]any{"projectId": projectID, "title": "x", "status": "nope"})
	resp, data := env.req(t, http.MethodPost, "/api/taskboard/tasks", string(bad))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad status = %d: %s", resp.StatusCode, data)
	}

	task := createBoardTask(t, env, projectID, "任务")
	noVersion, _ := json.Marshal(map[string]any{"title": "改名"})
	resp, data = env.req(t, http.MethodPatch, "/api/taskboard/tasks/"+task["id"].(string), string(noVersion))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing version = %d: %s", resp.StatusCode, data)
	}
}

func TestTaskboardRequiresAuth(t *testing.T) {
	env := newTestEnv(t)
	resp, err := http.Get(env.srvURL + "/api/taskboard/projects")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated list = %d, want 401", resp.StatusCode)
	}
}

func TestTaskboardOpenSession(t *testing.T) {
	env := newTestEnv(t)
	workspace := t.TempDir()
	project := createBoardProject(t, env, "看板项目", "SES", workspace)
	task := createBoardTask(t, env, project["id"].(string), "打开会话")
	taskID := task["id"].(string)

	resp, data := env.req(t, http.MethodPost, "/api/taskboard/tasks/"+taskID+"/open-session", "")
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("open session = %d: %s", resp.StatusCode, data)
	}
	var opened struct {
		Task    map[string]any `json:"task"`
		Session map[string]any `json:"session"`
		Action  string         `json:"action"`
	}
	if err := json.Unmarshal(data, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Action != "created" {
		t.Fatalf("action = %q, want created", opened.Action)
	}
	sessionID, _ := opened.Session["id"].(string)
	if sessionID == "" {
		t.Fatalf("session = %+v", opened.Session)
	}
	if opened.Task["sessionId"] != sessionID {
		t.Fatalf("task sessionId = %v, want %s", opened.Task["sessionId"], sessionID)
	}
	if opened.Session["cwd"] != workspace {
		t.Fatalf("session cwd = %v, want %s", opened.Session["cwd"], workspace)
	}

	// A second open focuses the same Session.
	resp, data = env.req(t, http.MethodPost, "/api/taskboard/tasks/"+taskID+"/open-session", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second open = %d: %s", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Action != "focused" || opened.Session["id"] != sessionID {
		t.Fatalf("second open = %+v", opened)
	}

	// Exit the stub pane; the next open reports the exited Session so the page
	// can offer Restart instead of silently starting another one.
	input, _ := json.Marshal(map[string]string{
		"data": base64.StdEncoding.EncodeToString([]byte("EXITNOW\r")),
	})
	resp, data = env.req(t, http.MethodPost, "/api/sessions/"+sessionID+"/input", string(input))
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("send exit = %d: %s", resp.StatusCode, data)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, data = env.req(t, http.MethodGet, "/api/sessions", "")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list sessions = %d: %s", resp.StatusCode, data)
		}
		var sessions []map[string]any
		if err := json.Unmarshal(data, &sessions); err != nil {
			t.Fatal(err)
		}
		for _, s := range sessions {
			if s["id"] == sessionID && s["state"] == "exited" {
				goto exited
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("session did not exit")
		}
		time.Sleep(50 * time.Millisecond)
	}
exited:
	resp, data = env.req(t, http.MethodPost, "/api/taskboard/tasks/"+taskID+"/open-session", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open exited session = %d: %s", resp.StatusCode, data)
	}
	if err := json.Unmarshal(data, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Action != "exited" || opened.Session["id"] != sessionID {
		t.Fatalf("open exited = %+v", opened)
	}
}

func TestSessionNameForTask(t *testing.T) {
	name := sessionNameForTask("CMS-1", "修复 v1.2: 搜索")
	if strings.ContainsAny(name, ":.") {
		t.Fatalf("session name %q contains a tmux separator", name)
	}
	if !strings.Contains(name, "CMS-1") {
		t.Fatalf("session name %q lost the identifier", name)
	}
}
