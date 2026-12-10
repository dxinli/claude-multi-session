package taskboard

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schemaVersion = 1

// Store owns the taskboard SQLite database.
type Store struct {
	db *sql.DB
}

// Open creates the state directory and opens tasks.db with WAL, foreign keys
// and a busy timeout. One connection serializes writes; WAL still lets the
// page read while a write is in flight.
func Open(stateDir string) (*Store, error) {
	if strings.TrimSpace(stateDir) == "" {
		return nil, errors.New("缺少状态目录")
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(stateDir, "tasks.db")
	dsn := "file:" + filepath.ToSlash(path) +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开任务数据库失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close releases the database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("读取任务数据库版本失败: %w", err)
	}
	if version > schemaVersion {
		return fmt.Errorf("任务数据库版本 %d 高于程序支持的 %d", version, schemaVersion)
	}
	if version == schemaVersion {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	statements := []string{
		`CREATE TABLE IF NOT EXISTS task_projects (
			id TEXT PRIMARY KEY,
			key TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			workspace_path TEXT NOT NULL,
			readme TEXT NOT NULL DEFAULT '',
			next_number INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS tasks (
			id TEXT PRIMARY KEY,
			identifier TEXT NOT NULL UNIQUE,
			project_id TEXT NOT NULL REFERENCES task_projects(id) ON DELETE CASCADE,
			title TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL CHECK (status IN ('backlog','todo','in_progress','in_review','blocked','done','cancelled')),
			priority TEXT NOT NULL DEFAULT 'none' CHECK (priority IN ('none','low','medium','high','urgent')),
			labels TEXT NOT NULL DEFAULT '[]',
			assignee TEXT NOT NULL DEFAULT '',
			start_date TEXT NOT NULL DEFAULT '',
			due_date TEXT NOT NULL DEFAULT '',
			parent_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
			branch TEXT NOT NULL DEFAULT '',
			session_id TEXT NOT NULL DEFAULT '',
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS tasks_project_status ON tasks(project_id, status)`,
		`CREATE INDEX IF NOT EXISTS tasks_updated ON tasks(updated_at)`,
		`CREATE TABLE IF NOT EXISTS task_blockers (
			task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
			blocker_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
			PRIMARY KEY (task_id, blocker_id),
			CHECK (task_id <> blocker_id)
		)`,
		`CREATE TABLE IF NOT EXISTS task_activities (
			id TEXT PRIMARY KEY,
			task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
			kind TEXT NOT NULL,
			actor TEXT NOT NULL DEFAULT '',
			body TEXT NOT NULL DEFAULT '',
			from_value TEXT NOT NULL DEFAULT '',
			to_value TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS task_activities_task ON task_activities(task_id, created_at)`,
	}
	for _, stmt := range statements {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return fmt.Errorf("创建任务数据库表失败: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------- projects ----------

// ListProjects returns all projects oldest first, with task counts.
func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, p.key, p.name, p.workspace_path, p.readme, p.next_number,
		       p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM tasks t WHERE t.project_id = p.id)
		FROM task_projects p
		ORDER BY p.created_at ASC, p.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Project, 0)
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProject returns one project with its task count.
func (s *Store) GetProject(ctx context.Context, id string) (Project, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.key, p.name, p.workspace_path, p.readme, p.next_number,
		       p.created_at, p.updated_at,
		       (SELECT COUNT(*) FROM tasks t WHERE t.project_id = p.id)
		FROM task_projects p WHERE p.id = ?`, id)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	return p, err
}

// CreateProject creates a project and picks a unique task key.
func (s *Store) CreateProject(ctx context.Context, in ProjectInput) (Project, error) {
	name, err := cleanText(in.Name, 100, "项目名")
	if err != nil {
		return Project{}, err
	}
	if name == "" {
		return Project{}, invalid("项目名不能为空")
	}
	workspace, err := validateWorkspacePath(in.WorkspacePath)
	if err != nil {
		return Project{}, err
	}
	readme, err := cleanText(in.Readme, 200000, "项目文档")
	if err != nil {
		return Project{}, err
	}
	key, err := s.projectKey(ctx, name, in.Key)
	if err != nil {
		return Project{}, err
	}
	now := nowString()
	p := Project{
		ID:            newID(),
		Key:           key,
		Name:          name,
		WorkspacePath: workspace,
		Readme:        readme,
		NextNumber:    1,
		CreatedAt:     parseTime(now),
		UpdatedAt:     parseTime(now),
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO task_projects (id, key, name, workspace_path, readme, next_number, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?)`,
		p.ID, p.Key, p.Name, p.WorkspacePath, p.Readme, now, now); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Project{}, invalid("项目前缀已存在: %s", key)
		}
		return Project{}, err
	}
	return p, nil
}

// UpdateProject applies optional edits. The key is immutable: identifiers
// already embed it.
func (s *Store) UpdateProject(ctx context.Context, id string, patch ProjectPatch) (Project, error) {
	current, err := s.GetProject(ctx, id)
	if err != nil {
		return Project{}, err
	}
	next := current
	changed := false
	if patch.Name != nil {
		name, err := cleanText(*patch.Name, 100, "项目名")
		if err != nil {
			return Project{}, err
		}
		if name == "" {
			return Project{}, invalid("项目名不能为空")
		}
		if name != next.Name {
			next.Name = name
			changed = true
		}
	}
	if patch.WorkspacePath != nil {
		workspace, err := validateWorkspacePath(*patch.WorkspacePath)
		if err != nil {
			return Project{}, err
		}
		if workspace != next.WorkspacePath {
			next.WorkspacePath = workspace
			changed = true
		}
	}
	if patch.Readme != nil {
		readme, err := cleanText(*patch.Readme, 200000, "项目文档")
		if err != nil {
			return Project{}, err
		}
		if readme != next.Readme {
			next.Readme = readme
			changed = true
		}
	}
	if !changed {
		return current, nil
	}
	now := nowString()
	if _, err := s.db.ExecContext(ctx, `
		UPDATE task_projects SET name = ?, workspace_path = ?, readme = ?, updated_at = ? WHERE id = ?`,
		next.Name, next.WorkspacePath, next.Readme, now, id); err != nil {
		return Project{}, err
	}
	next.UpdatedAt = parseTime(now)
	return next, nil
}

// DeleteProject removes an empty project. Tasks must be deleted first so a
// stray click cannot cascade-delete a board.
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE project_id = ?`, id).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return ErrProjectHasTasks
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM task_projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) projectKey(ctx context.Context, name, requested string) (string, error) {
	if requested != "" {
		key := strings.ToUpper(strings.TrimSpace(requested))
		if !projectKeyRE.MatchString(key) {
			return "", invalid("项目前缀必须是 2–6 位大写字母或数字，且以字母开头")
		}
		exists, err := s.keyExists(ctx, key)
		if err != nil {
			return "", err
		}
		if exists {
			return "", invalid("项目前缀已存在: %s", key)
		}
		return key, nil
	}
	base := deriveProjectKey(name)
	for i := 0; i < 100; i++ {
		candidate := base
		if i > 0 {
			candidate = truncateKey(base, 5) + strconv.Itoa(i+1)
			if len(candidate) > 6 {
				candidate = candidate[:6]
			}
		}
		exists, err := s.keyExists(ctx, candidate)
		if err != nil {
			return "", err
		}
		if !exists {
			return candidate, nil
		}
	}
	return "", invalid("无法为项目生成唯一前缀")
}

func (s *Store) keyExists(ctx context.Context, key string) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM task_projects WHERE key = ?`, key).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

var projectKeyRE = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,5}$`)

func deriveProjectKey(name string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(name) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() >= 4 {
			break
		}
	}
	if b.Len() < 2 {
		return "TASK"
	}
	return b.String()
}

func truncateKey(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func scanProject(sc scanner) (Project, error) {
	var p Project
	var created, updated string
	if err := sc.Scan(&p.ID, &p.Key, &p.Name, &p.WorkspacePath, &p.Readme, &p.NextNumber,
		&created, &updated, &p.TaskCount); err != nil {
		return Project{}, err
	}
	p.CreatedAt = parseTime(created)
	p.UpdatedAt = parseTime(updated)
	return p, nil
}

// ---------- tasks ----------

const taskSelect = `
	SELECT t.id, t.identifier, t.project_id, t.title, t.description, t.status, t.priority,
	       t.labels, t.assignee, t.start_date, t.due_date, t.parent_id, t.branch, t.session_id,
	       t.version, t.created_at, t.updated_at, p.name, p.key,
	       (SELECT COUNT(*) FROM task_activities a WHERE a.task_id = t.id AND a.kind = 'comment')
	FROM tasks t JOIN task_projects p ON p.id = t.project_id`

// ListTasks returns tasks for the board, ordered by priority, due date and
// last update. Blockers and activities are only loaded by GetTask.
func (s *Store) ListTasks(ctx context.Context, f TaskFilter) ([]Task, error) {
	where := make([]string, 0, 5)
	args := make([]any, 0, 10)
	if projectID := strings.TrimSpace(f.ProjectID); projectID != "" {
		where = append(where, "t.project_id = ?")
		args = append(args, projectID)
	}
	if status := strings.TrimSpace(f.Status); status != "" {
		st := Status(status)
		if !st.Valid() {
			return nil, invalid("未知任务状态: %s", status)
		}
		where = append(where, "t.status = ?")
		args = append(args, status)
	}
	if priority := strings.TrimSpace(f.Priority); priority != "" {
		p := Priority(priority)
		if !p.Valid() {
			return nil, invalid("未知优先级: %s", priority)
		}
		where = append(where, "t.priority = ?")
		args = append(args, priority)
	}
	if assignee := strings.TrimSpace(f.Assignee); assignee != "" {
		where = append(where, "t.assignee = ?")
		args = append(args, assignee)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, `(instr(lower(t.title), lower(?)) > 0
			OR instr(lower(t.description), lower(?)) > 0
			OR instr(lower(t.identifier), lower(?)) > 0
			OR instr(lower(t.labels), lower(?)) > 0
			OR instr(lower(t.assignee), lower(?)) > 0)`)
		for i := 0; i < 5; i++ {
			args = append(args, q)
		}
	}
	query := taskSelect
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += `
		ORDER BY CASE t.priority
			WHEN 'urgent' THEN 4 WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END DESC,
			CASE WHEN t.due_date = '' THEN 1 ELSE 0 END ASC,
			t.due_date ASC,
			t.updated_at DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Task, 0)
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// GetTask returns one task with its blockers and activity timeline.
func (s *Store) GetTask(ctx context.Context, id string) (Task, error) {
	row := s.db.QueryRowContext(ctx, taskSelect+" WHERE t.id = ?", id)
	t, err := scanTask(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	if t.BlockedBy, err = s.blockers(ctx, id); err != nil {
		return Task{}, err
	}
	if t.Activities, err = s.activities(ctx, id); err != nil {
		return Task{}, err
	}
	return t, nil
}

// CreateTask allocates the next identifier inside a transaction and records a
// created activity.
func (s *Store) CreateTask(ctx context.Context, in TaskInput) (Task, error) {
	projectID := strings.TrimSpace(in.ProjectID)
	if projectID == "" {
		return Task{}, invalid("必须指定项目")
	}
	title, err := cleanTitle(in.Title)
	if err != nil {
		return Task{}, err
	}
	description, err := cleanText(in.Description, 200000, "描述")
	if err != nil {
		return Task{}, err
	}
	status := in.Status
	if status == "" {
		status = StatusTodo
	}
	if !status.Valid() {
		return Task{}, invalid("未知任务状态: %s", status)
	}
	priority := in.Priority
	if priority == "" {
		priority = PriorityNone
	}
	if !priority.Valid() {
		return Task{}, invalid("未知优先级: %s", priority)
	}
	labels, err := normalizeLabels(in.Labels)
	if err != nil {
		return Task{}, err
	}
	assignee, err := cleanText(in.Assignee, 80, "负责人")
	if err != nil {
		return Task{}, err
	}
	startDate, err := validateDate(in.StartDate, "开始日期")
	if err != nil {
		return Task{}, err
	}
	dueDate, err := validateDate(in.DueDate, "截止日期")
	if err != nil {
		return Task{}, err
	}
	branch, err := cleanText(in.Branch, 200, "分支")
	if err != nil {
		return Task{}, err
	}
	actor := strings.TrimSpace(in.Actor)
	if actor == "" {
		actor = "我"
	}
	if len([]rune(actor)) > 80 {
		return Task{}, invalid("操作者名过长")
	}
	parentID := strings.TrimSpace(in.ParentID)
	blockedBy := normalizeIDs(in.BlockedBy)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()

	var key string
	if err := tx.QueryRowContext(ctx, `SELECT key FROM task_projects WHERE id = ?`, projectID).Scan(&key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrNotFound
		}
		return Task{}, err
	}
	if err := validateTaskRefs(ctx, tx, projectID, "", parentID, blockedBy); err != nil {
		return Task{}, err
	}
	now := nowString()
	if _, err := tx.ExecContext(ctx, `UPDATE task_projects SET next_number = next_number + 1, updated_at = ? WHERE id = ?`, now, projectID); err != nil {
		return Task{}, err
	}
	var next int
	if err := tx.QueryRowContext(ctx, `SELECT next_number FROM task_projects WHERE id = ?`, projectID).Scan(&next); err != nil {
		return Task{}, err
	}
	identifier := key + "-" + strconv.Itoa(next-1)
	id := newID()
	labelsJSON := encodeLabels(labels)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO tasks (id, identifier, project_id, title, description, status, priority,
			labels, assignee, start_date, due_date, parent_id, branch, session_id, version,
			created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', 1, ?, ?)`,
		id, identifier, projectID, title, description, string(status), string(priority),
		labelsJSON, assignee, startDate, dueDate, nullable(parentID), branch, now, now); err != nil {
		return Task{}, err
	}
	if err := replaceBlockers(ctx, tx, id, blockedBy); err != nil {
		return Task{}, err
	}
	if err := insertActivity(ctx, tx, id, ActivityCreated, actor, "创建了任务", "", "", now); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// UpdateTask applies a versioned patch. The version is mandatory so two
// clients cannot silently overwrite each other.
func (s *Store) UpdateTask(ctx context.Context, id string, version int, patch TaskPatch) (Task, error) {
	if version <= 0 {
		return Task{}, ErrMissingVersion
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()

	current, err := loadCurrentTask(ctx, tx, id)
	if err != nil {
		return Task{}, err
	}
	if current.Version != version {
		return Task{}, &VersionConflict{Expected: version, Actual: current.Version}
	}

	next := current
	changed := false
	var statusFrom, statusTo, priorityFrom, priorityTo, assigneeFrom, assigneeTo string
	if patch.Title != nil {
		title, err := cleanTitle(*patch.Title)
		if err != nil {
			return Task{}, err
		}
		if title != next.Title {
			next.Title = title
			changed = true
		}
	}
	if patch.Description != nil {
		description, err := cleanText(*patch.Description, 200000, "描述")
		if err != nil {
			return Task{}, err
		}
		if description != next.Description {
			next.Description = description
			changed = true
		}
	}
	if patch.Status != nil {
		status := *patch.Status
		if !status.Valid() {
			return Task{}, invalid("未知任务状态: %s", status)
		}
		if status != next.Status {
			statusFrom, statusTo = string(next.Status), string(status)
			next.Status = status
			changed = true
		}
	}
	if patch.Priority != nil {
		priority := *patch.Priority
		if !priority.Valid() {
			return Task{}, invalid("未知优先级: %s", priority)
		}
		if priority != next.Priority {
			priorityFrom, priorityTo = string(next.Priority), string(priority)
			next.Priority = priority
			changed = true
		}
	}
	if patch.Labels != nil {
		labels, err := normalizeLabels(*patch.Labels)
		if err != nil {
			return Task{}, err
		}
		if !equalStrings(labels, next.Labels) {
			next.Labels = labels
			changed = true
		}
	}
	if patch.Assignee != nil {
		assignee, err := cleanText(*patch.Assignee, 80, "负责人")
		if err != nil {
			return Task{}, err
		}
		if assignee != next.Assignee {
			assigneeFrom, assigneeTo = next.Assignee, assignee
			next.Assignee = assignee
			changed = true
		}
	}
	if patch.StartDate != nil {
		startDate, err := validateDate(*patch.StartDate, "开始日期")
		if err != nil {
			return Task{}, err
		}
		if startDate != next.StartDate {
			next.StartDate = startDate
			changed = true
		}
	}
	if patch.DueDate != nil {
		dueDate, err := validateDate(*patch.DueDate, "截止日期")
		if err != nil {
			return Task{}, err
		}
		if dueDate != next.DueDate {
			next.DueDate = dueDate
			changed = true
		}
	}
	if patch.ParentID != nil {
		parentID := strings.TrimSpace(*patch.ParentID)
		if parentID != next.ParentID {
			if parentID != "" {
				if err := validateTaskRefs(ctx, tx, current.ProjectID, id, parentID, nil); err != nil {
					return Task{}, err
				}
			}
			next.ParentID = parentID
			changed = true
		}
	}
	if patch.Branch != nil {
		branch, err := cleanText(*patch.Branch, 200, "分支")
		if err != nil {
			return Task{}, err
		}
		if branch != next.Branch {
			next.Branch = branch
			changed = true
		}
	}
	var newBlockers []string
	if patch.BlockedBy != nil {
		newBlockers = normalizeIDs(*patch.BlockedBy)
		if err := validateTaskRefs(ctx, tx, current.ProjectID, id, "", newBlockers); err != nil {
			return Task{}, err
		}
	}
	if !changed && patch.BlockedBy == nil {
		if err := tx.Rollback(); err != nil {
			return Task{}, err
		}
		return s.GetTask(ctx, id)
	}

	now := nowString()
	sets := []string{"version = version + 1", "updated_at = ?"}
	args := []any{now}
	if next.Title != current.Title {
		sets = append(sets, "title = ?")
		args = append(args, next.Title)
	}
	if next.Description != current.Description {
		sets = append(sets, "description = ?")
		args = append(args, next.Description)
	}
	if next.Status != current.Status {
		sets = append(sets, "status = ?")
		args = append(args, string(next.Status))
	}
	if next.Priority != current.Priority {
		sets = append(sets, "priority = ?")
		args = append(args, string(next.Priority))
	}
	if !equalStrings(next.Labels, current.Labels) {
		sets = append(sets, "labels = ?")
		args = append(args, encodeLabels(next.Labels))
	}
	if next.Assignee != current.Assignee {
		sets = append(sets, "assignee = ?")
		args = append(args, next.Assignee)
	}
	if next.StartDate != current.StartDate {
		sets = append(sets, "start_date = ?")
		args = append(args, next.StartDate)
	}
	if next.DueDate != current.DueDate {
		sets = append(sets, "due_date = ?")
		args = append(args, next.DueDate)
	}
	if next.ParentID != current.ParentID {
		sets = append(sets, "parent_id = ?")
		args = append(args, nullable(next.ParentID))
	}
	if next.Branch != current.Branch {
		sets = append(sets, "branch = ?")
		args = append(args, next.Branch)
	}
	args = append(args, id, version)
	res, err := tx.ExecContext(ctx, "UPDATE tasks SET "+strings.Join(sets, ", ")+" WHERE id = ? AND version = ?", args...)
	if err != nil {
		return Task{}, err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		actual, err := currentVersion(ctx, tx, id)
		if err != nil {
			return Task{}, err
		}
		return Task{}, &VersionConflict{Expected: version, Actual: actual}
	}
	if patch.BlockedBy != nil {
		if err := replaceBlockers(ctx, tx, id, newBlockers); err != nil {
			return Task{}, err
		}
	}
	at := parseTime(now)
	if statusFrom != "" {
		if err := insertActivity(ctx, tx, id, ActivityStatus, "我", "", statusFrom, statusTo, formatTime(at)); err != nil {
			return Task{}, err
		}
		at = at.Add(time.Microsecond)
	}
	if priorityFrom != "" {
		if err := insertActivity(ctx, tx, id, ActivityPriority, "我", "", priorityFrom, priorityTo, formatTime(at)); err != nil {
			return Task{}, err
		}
		at = at.Add(time.Microsecond)
	}
	if assigneeFrom != assigneeTo || (patch.Assignee != nil && assigneeFrom == "" && assigneeTo != "") {
		if err := insertActivity(ctx, tx, id, ActivityAssignee, "我", "", assigneeFrom, assigneeTo, formatTime(at)); err != nil {
			return Task{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, id)
}

// DeleteTask removes one task and its activities/blockers.
func (s *Store) DeleteTask(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddComment appends a comment activity. It updates the task's "last activity"
// time but not its version: comments are append-only.
func (s *Store) AddComment(ctx context.Context, taskID string, in CommentInput) (Activity, error) {
	body, err := cleanText(in.Body, 10000, "评论")
	if err != nil {
		return Activity{}, err
	}
	if body == "" {
		return Activity{}, invalid("评论不能为空")
	}
	actor := strings.TrimSpace(in.Actor)
	if actor == "" {
		actor = "我"
	}
	if len([]rune(actor)) > 80 {
		return Activity{}, invalid("操作者名过长")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Activity{}, err
	}
	defer tx.Rollback()
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT 1 FROM tasks WHERE id = ?`, taskID).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Activity{}, ErrNotFound
		}
		return Activity{}, err
	}
	now := nowString()
	a := Activity{
		ID:        newID(),
		TaskID:    taskID,
		Kind:      ActivityComment,
		Actor:     actor,
		Body:      body,
		CreatedAt: parseTime(now),
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO task_activities (id, task_id, kind, actor, body, from_value, to_value, created_at)
		VALUES (?, ?, ?, ?, ?, '', '', ?)`,
		a.ID, a.TaskID, a.Kind, a.Actor, a.Body, now); err != nil {
		return Activity{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tasks SET updated_at = ? WHERE id = ?`, now, taskID); err != nil {
		return Activity{}, err
	}
	if err := tx.Commit(); err != nil {
		return Activity{}, err
	}
	return a, nil
}

// LinkSession records the Session opened from a Task and bumps its version.
func (s *Store) LinkSession(ctx context.Context, taskID, sessionID, sessionName string) (Task, error) {
	taskID = strings.TrimSpace(taskID)
	sessionID = strings.TrimSpace(sessionID)
	if taskID == "" || sessionID == "" {
		return Task{}, invalid("缺少任务或会话")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRowContext(ctx, `SELECT session_id FROM tasks WHERE id = ?`, taskID).Scan(&current); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrNotFound
		}
		return Task{}, err
	}
	if current == sessionID {
		if err := tx.Rollback(); err != nil {
			return Task{}, err
		}
		return s.GetTask(ctx, taskID)
	}
	now := nowString()
	if _, err := tx.ExecContext(ctx,
		`UPDATE tasks SET session_id = ?, version = version + 1, updated_at = ? WHERE id = ?`,
		sessionID, now, taskID); err != nil {
		return Task{}, err
	}
	if err := insertActivity(ctx, tx, taskID, ActivitySession, "我", sessionName, current, sessionID, now); err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, taskID)
}

// ---------- helpers ----------

type scanner interface {
	Scan(dest ...any) error
}

type currentTask struct {
	ID          string
	ProjectID   string
	Title       string
	Description string
	Status      Status
	Priority    Priority
	Labels      []string
	Assignee    string
	StartDate   string
	DueDate     string
	ParentID    string
	Branch      string
	SessionID   string
	Version     int
}

func loadCurrentTask(ctx context.Context, tx *sql.Tx, id string) (currentTask, error) {
	var c currentTask
	var status, priority, labels string
	var parent sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT id, project_id, title, description, status, priority, labels, assignee,
		       start_date, due_date, parent_id, branch, session_id, version
		FROM tasks WHERE id = ?`, id).Scan(
		&c.ID, &c.ProjectID, &c.Title, &c.Description, &status, &priority, &labels,
		&c.Assignee, &c.StartDate, &c.DueDate, &parent, &c.Branch, &c.SessionID, &c.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return currentTask{}, ErrNotFound
	}
	if err != nil {
		return currentTask{}, err
	}
	c.Status = Status(status)
	c.Priority = Priority(priority)
	if parent.Valid {
		c.ParentID = parent.String
	}
	if labels != "" {
		if err := json.Unmarshal([]byte(labels), &c.Labels); err != nil {
			return currentTask{}, fmt.Errorf("解析任务标签失败: %w", err)
		}
	}
	if c.Labels == nil {
		c.Labels = []string{}
	}
	return c, nil
}

func scanTask(sc scanner) (Task, error) {
	var t Task
	var status, priority, labels, created, updated string
	var parent sql.NullString
	if err := sc.Scan(&t.ID, &t.Identifier, &t.ProjectID, &t.Title, &t.Description,
		&status, &priority, &labels, &t.Assignee, &t.StartDate, &t.DueDate, &parent,
		&t.Branch, &t.SessionID, &t.Version, &created, &updated, &t.ProjectName,
		&t.ProjectKey, &t.CommentCount); err != nil {
		return Task{}, err
	}
	t.Status = Status(status)
	t.Priority = Priority(priority)
	if parent.Valid {
		t.ParentID = parent.String
	}
	if labels != "" {
		if err := json.Unmarshal([]byte(labels), &t.Labels); err != nil {
			return Task{}, fmt.Errorf("解析任务标签失败: %w", err)
		}
	}
	if t.Labels == nil {
		t.Labels = []string{}
	}
	t.CreatedAt = parseTime(created)
	t.UpdatedAt = parseTime(updated)
	return t, nil
}

func (s *Store) blockers(ctx context.Context, taskID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT blocker_id FROM task_blockers WHERE task_id = ? ORDER BY blocker_id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *Store) activities(ctx context.Context, taskID string) ([]Activity, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, task_id, kind, actor, body, from_value, to_value, created_at
		FROM task_activities WHERE task_id = ? ORDER BY created_at ASC, id ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Activity, 0)
	for rows.Next() {
		var a Activity
		var created string
		if err := rows.Scan(&a.ID, &a.TaskID, &a.Kind, &a.Actor, &a.Body, &a.FromValue, &a.ToValue, &created); err != nil {
			return nil, err
		}
		a.CreatedAt = parseTime(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

func validateTaskRefs(ctx context.Context, tx *sql.Tx, projectID, id, parentID string, blockers []string) error {
	if parentID != "" {
		var parentProject, parentParent sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT project_id, parent_id FROM tasks WHERE id = ?`, parentID).Scan(&parentProject, &parentParent); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("父任务不存在: %s", parentID)
			}
			return err
		}
		if parentProject.String != projectID {
			return invalid("父任务必须属于同一项目")
		}
		if err := parentCycle(ctx, tx, id, parentID); err != nil {
			return err
		}
	}
	for _, blocker := range blockers {
		if id != "" && blocker == id {
			return invalid("任务不能阻塞自己")
		}
		var blockerProject string
		if err := tx.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id = ?`, blocker).Scan(&blockerProject); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return invalid("阻塞任务不存在: %s", blocker)
			}
			return err
		}
		if blockerProject != projectID {
			return invalid("阻塞任务必须属于同一项目")
		}
		if id != "" {
			cycle, err := blockerCycle(ctx, tx, id, blocker)
			if err != nil {
				return err
			}
			if cycle {
				return invalid("阻塞关系会形成循环")
			}
		}
	}
	return nil
}

func parentCycle(ctx context.Context, tx *sql.Tx, id, parentID string) error {
	if id == "" {
		return nil
	}
	seen := make(map[string]bool)
	cur := parentID
	for i := 0; i < 100 && cur != ""; i++ {
		if cur == id {
			return invalid("父任务会形成循环")
		}
		if seen[cur] {
			return invalid("父任务链存在循环")
		}
		seen[cur] = true
		var next sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT parent_id FROM tasks WHERE id = ?`, cur).Scan(&next); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		if !next.Valid {
			return nil
		}
		cur = next.String
	}
	return nil
}

func blockerCycle(ctx context.Context, tx *sql.Tx, id, blockerID string) (bool, error) {
	stack := []string{blockerID}
	seen := make(map[string]bool)
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == id {
			return true, nil
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		rows, err := tx.QueryContext(ctx, `SELECT blocker_id FROM task_blockers WHERE task_id = ?`, cur)
		if err != nil {
			return false, err
		}
		for rows.Next() {
			var next string
			if err := rows.Scan(&next); err != nil {
				rows.Close()
				return false, err
			}
			stack = append(stack, next)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return false, err
		}
		if err := rows.Close(); err != nil {
			return false, err
		}
	}
	return false, nil
}

func replaceBlockers(ctx context.Context, tx *sql.Tx, taskID string, blockers []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM task_blockers WHERE task_id = ?`, taskID); err != nil {
		return err
	}
	for _, blocker := range blockers {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO task_blockers (task_id, blocker_id) VALUES (?, ?)`, taskID, blocker); err != nil {
			return err
		}
	}
	return nil
}

func insertActivity(ctx context.Context, tx *sql.Tx, taskID, kind, actor, body, from, to, at string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO task_activities (id, task_id, kind, actor, body, from_value, to_value, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		newID(), taskID, kind, actor, body, from, to, at)
	return err
}

func currentVersion(ctx context.Context, tx *sql.Tx, id string) (int, error) {
	var version int
	if err := tx.QueryRowContext(ctx, `SELECT version FROM tasks WHERE id = ?`, id).Scan(&version); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return version, nil
}

func cleanTitle(s string) (string, error) {
	s, err := cleanText(s, 200, "标题")
	if err != nil {
		return "", err
	}
	if s == "" {
		return "", invalid("标题不能为空")
	}
	if strings.ContainsAny(s, "\r\n\x00") {
		return "", invalid("标题不能包含换行或 NUL")
	}
	return s, nil
}

func cleanText(s string, max int, field string) (string, error) {
	s = strings.TrimSpace(s)
	if len([]rune(s)) > max {
		return "", invalid("%s过长（最多 %d 字）", field, max)
	}
	return s, nil
}

func validateDate(s, field string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return "", invalid("%s格式应为 YYYY-MM-DD", field)
	}
	return s, nil
}

func validateWorkspacePath(path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", invalid("必须指定工作目录")
	}
	if !filepath.IsAbs(path) {
		return "", invalid("工作目录必须是绝对路径")
	}
	path = filepath.Clean(path)
	st, err := os.Stat(path)
	if err != nil {
		return "", invalid("工作目录不可访问: %v", err)
	}
	if !st.IsDir() {
		return "", invalid("工作目录不是目录: %s", path)
	}
	return path, nil
}

func normalizeLabels(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, label := range in {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		if len([]rune(label)) > 40 {
			return nil, invalid("标签过长: %s", label)
		}
		key := strings.ToLower(label)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, label)
		if len(out) > 20 {
			return nil, invalid("标签最多 20 个")
		}
	}
	return out, nil
}

func normalizeIDs(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, id := range in {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func encodeLabels(labels []string) string {
	if labels == nil {
		labels = []string{}
	}
	data, err := json.Marshal(labels)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func nullable(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func nowString() string {
	return formatTime(time.Now().UTC())
}

func formatTime(t time.Time) string {
	return t.Format(time.RFC3339Nano)
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func newID() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("读取随机数失败: " + err.Error())
	}
	return hex.EncodeToString(b[:])
}
