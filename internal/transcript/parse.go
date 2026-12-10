package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
)

// envelope is the shallow, common part of a transcript line. Large payloads
// (message, toolUseResult) stay raw until the event type needs them.
type envelope struct {
	Type              string  `json:"type"`
	Subtype           string  `json:"subtype"`
	UUID              string  `json:"uuid"`
	ParentUUID        *string `json:"parentUuid"`
	LogicalParentUUID *string `json:"logicalParentUuid"`

	SessionID    string `json:"sessionId"`
	CWD          string `json:"cwd"`
	RelocatedCWD string `json:"relocatedCwd"`
	Timestamp    string `json:"timestamp"`

	IsSidechain               bool    `json:"isSidechain"`
	IsMeta                    bool    `json:"isMeta"`
	IsCompactSummary          bool    `json:"isCompactSummary"`
	IsVisibleInTranscriptOnly bool    `json:"isVisibleInTranscriptOnly"`
	QueueTranscriptOnly       bool    `json:"queueTranscriptOnly"`
	TurnCompanion             bool    `json:"turnCompanion"`
	Origin                    *origin `json:"origin"`

	Message                 json.RawMessage `json:"message"`
	ToolUseResult           json.RawMessage `json:"toolUseResult"`
	PermissionDecision      json.RawMessage `json:"permissionDecision"`
	SourceToolAssistantUUID string          `json:"sourceToolAssistantUUID"`

	Content json.RawMessage `json:"content"`
	Level   string          `json:"level"`
	// Params is only on api-request events. Its model and betas reveal the
	// context window claude is running with (the context-1m beta).
	Params *struct {
		Model string   `json:"model"`
		Betas []string `json:"betas"`
	} `json:"params"`
	// PermissionMode is the TUI's permission mode when the event was written
	// (for example "default", "auto", "acceptEdits" or "plan").
	PermissionMode string `json:"permissionMode"`

	WorktreeSession *struct {
		OriginalCWD  string `json:"originalCwd"`
		WorktreePath string `json:"worktreePath"`
	} `json:"worktreeSession"`
}

type origin struct {
	Kind string `json:"kind"`
}

type message struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Model   string          `json:"model"`
	Content json.RawMessage `json:"content"`
	Usage   *usage          `json:"usage"`
}

// usage is the token accounting attached to an assistant message. The next
// request's prompt size is input + cache creation + cache read; output tokens
// are the reply this turn produced.
type usage struct {
	InputTokens              int `json:"input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	OutputTokens             int `json:"output_tokens"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Name      string          `json:"name"`
	ID        string          `json:"id"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   *bool           `json:"is_error"`
	Source    *struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

// parsedEvent keeps only what Timeline rendering needs, so noise lines cost
// little memory.
type parsedEvent struct {
	Offset    int64
	Type      string
	Subtype   string
	UUID      string
	Parent    *string
	Logical   *string
	CWD       string
	Timestamp string

	IsSidechain               bool
	IsMeta                    bool
	IsCompactSummary          bool
	IsVisibleInTranscriptOnly bool
	QueueTranscriptOnly       bool
	TurnCompanion             bool
	OriginKind                string

	MessageID string
	Blocks    []block
	Text      string
	HasText   bool

	SystemText     string
	Level          string
	PermissionMode string
	Model          string
	ContextTokens  int

	ToolUseResult           json.RawMessage
	PermissionDecision      json.RawMessage
	SourceToolAssistantUUID string
}

type fileMeta struct {
	sessionID      string
	cwd            string
	model          string
	permissionMode string
	contextTokens  int
	contextWindow  int
}

// contextWindowFor maps the request's model and beta flags to the context
// window in tokens. The context-1m beta is authoritative; otherwise only
// recognizable Claude models get a value. An unknown third-party model returns
// 0 and the page shows tokens without a percentage rather than inventing a
// limit.
func contextWindowFor(model string, betas []string) int {
	for _, beta := range betas {
		if strings.Contains(beta, "context-1m") {
			return 1_000_000
		}
	}
	m := strings.ToLower(model)
	if strings.Contains(m, "[1m]") || strings.Contains(m, "-1m") {
		return 1_000_000
	}
	if strings.HasPrefix(m, "claude") {
		return 200_000
	}
	return 0
}

// readEvents parses every valid line, preserving byte offsets. Invalid JSON,
// NUL padding and blank lines are skipped; a partial final line is skipped
// because it cannot be rendered yet.
func readEvents(r io.Reader) ([]parsedEvent, fileMeta) {
	var (
		events []parsedEvent
		meta   fileMeta
	)
	br := bufio.NewReaderSize(r, 64*1024)
	var offset int64
	for {
		chunk, err := br.ReadBytes('\n')
		if len(chunk) == 0 && err != nil {
			break
		}
		raw := chunk
		if i := bytes.IndexByte(raw, 0); i >= 0 {
			raw = raw[:i]
		}
		raw = bytes.TrimSpace(raw)

		var env envelope
		if len(raw) > 0 && json.Unmarshal(raw, &env) == nil {
			meta.sessionID = firstNonEmpty(env.SessionID, meta.sessionID)
			if env.CWD != "" {
				meta.cwd = env.CWD
			}
			if env.Type == "relocated" && env.RelocatedCWD != "" {
				meta.cwd = env.RelocatedCWD
			}
			if env.Type == "worktree-state" && env.WorktreeSession != nil && env.WorktreeSession.WorktreePath != "" {
				meta.cwd = env.WorktreeSession.WorktreePath
			}
			if env.Type == "api-request" && env.Params != nil {
				if w := contextWindowFor(env.Params.Model, env.Params.Betas); w > 0 {
					meta.contextWindow = w
				}
			}
			if env.UUID != "" || env.Type == "user" || env.Type == "assistant" || env.Type == "system" {
				ev := parseEvent(offset, env)
				events = append(events, ev)
				// The newest values win: the Composer shows the current model,
				// permission mode and prompt size, not the first turn's.
				if ev.Model != "" {
					meta.model = ev.Model
				}
				if ev.PermissionMode != "" {
					meta.permissionMode = ev.PermissionMode
				}
				if ev.ContextTokens > 0 {
					meta.contextTokens = ev.ContextTokens
				}
				// A /clear may stay in the same transcript (same Session ID).
				// The cleared conversation's usage is not the current context;
				// the next assistant turn writes the new value.
				if isClearCommand(ev) {
					meta.contextTokens = 0
				}
			}
		}
		offset += int64(len(chunk))
		if err != nil {
			break
		}
	}
	return events, meta
}

// isClearCommand reports whether the event is Claude Code's /clear command.
// Depending on the CLI version /clear keeps the Session ID and appends the
// command to the same transcript, so the previous turn's usage must not be
// mistaken for the new context.
func isClearCommand(ev parsedEvent) bool {
	if ev.Type != "user" {
		return false
	}
	text := strings.TrimSpace(ev.Text)
	return text == "/clear" || strings.Contains(text, "<command-name>/clear</command-name>")
}

func parseEvent(offset int64, env envelope) parsedEvent {
	ev := parsedEvent{
		Offset:                    offset,
		Type:                      env.Type,
		Subtype:                   env.Subtype,
		UUID:                      env.UUID,
		Parent:                    env.ParentUUID,
		Logical:                   env.LogicalParentUUID,
		CWD:                       env.CWD,
		Timestamp:                 env.Timestamp,
		IsSidechain:               env.IsSidechain,
		IsMeta:                    env.IsMeta,
		IsCompactSummary:          env.IsCompactSummary,
		IsVisibleInTranscriptOnly: env.IsVisibleInTranscriptOnly,
		QueueTranscriptOnly:       env.QueueTranscriptOnly,
		TurnCompanion:             env.TurnCompanion,
		ToolUseResult:             env.ToolUseResult,
		PermissionDecision:        env.PermissionDecision,
		SourceToolAssistantUUID:   env.SourceToolAssistantUUID,
		Level:                     env.Level,
		PermissionMode:            env.PermissionMode,
	}
	if env.Origin != nil {
		ev.OriginKind = env.Origin.Kind
	}
	switch env.Type {
	case "user", "assistant":
		var msg message
		if len(env.Message) > 0 && json.Unmarshal(env.Message, &msg) == nil {
			ev.MessageID = msg.ID
			ev.Model = msg.Model
			if msg.Usage != nil {
				ev.ContextTokens = msg.Usage.InputTokens + msg.Usage.CacheCreationInputTokens + msg.Usage.CacheReadInputTokens
			}
			text, blocks := parseContent(msg.Content)
			if text != "" {
				ev.Text = text
				ev.HasText = true
			}
			ev.Blocks = blocks
		}
	case "system":
		ev.SystemText = rawString(env.Content)
	}
	return ev
}

// parseContent handles message.content being either a bare string (human
// prompts) or an array of blocks (assistant replies, tool results).
func parseContent(raw json.RawMessage) (string, []block) {
	if len(raw) == 0 {
		return "", nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text, nil
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) == nil {
		return "", blocks
	}
	return "", nil
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// reachableSet walks parentUuid from the newest conversation event. It also
// pulls in parallel tool_result siblings: those results are not ancestors of
// the final event, but their tool_use is on the branch.
func reachableSet(events []parsedEvent) map[string]bool {
	index := make(map[string]int, len(events))
	for i, ev := range events {
		if ev.UUID != "" && !ev.IsSidechain {
			index[ev.UUID] = i
		}
	}
	if len(index) == 0 {
		return nil
	}

	tip := ""
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].UUID != "" && !events[i].IsSidechain {
			tip = events[i].UUID
			break
		}
	}
	reachable := make(map[string]bool)
	for tip != "" && !reachable[tip] {
		reachable[tip] = true
		ev, ok := index[tip]
		if !ok {
			break
		}
		next := ""
		if events[ev].Parent != nil {
			next = *events[ev].Parent
		}
		if next == "" && events[ev].Type == "system" && events[ev].Subtype == "compact_boundary" && events[ev].Logical != nil {
			next = *events[ev].Logical
		}
		if _, ok := index[next]; !ok {
			break
		}
		tip = next
	}

	tools := make(map[string]bool)
	for _, ev := range events {
		if ev.IsSidechain || ev.Type != "assistant" || !reachable[ev.UUID] {
			continue
		}
		for _, b := range ev.Blocks {
			if b.Type == "tool_use" && b.ID != "" {
				tools[b.ID] = true
			}
		}
	}
	for _, ev := range events {
		if ev.IsSidechain || ev.Type != "user" {
			continue
		}
		for _, b := range ev.Blocks {
			if b.Type == "tool_result" && tools[b.ToolUseID] {
				reachable[ev.UUID] = true
				break
			}
		}
	}
	return reachable
}

// renderItems turns the active branch into render-ready items in file order.
func renderItems(events []parsedEvent) []Item {
	reachable := reachableSet(events)
	r := &renderer{pending: -1, tools: make(map[string]int), sourceTools: make(map[string][]int)}
	for _, ev := range events {
		if ev.UUID != "" && reachable != nil && !reachable[ev.UUID] {
			continue
		}
		switch ev.Type {
		case "user":
			r.user(ev)
		case "assistant":
			r.assistant(ev)
		case "system":
			r.system(ev)
		}
	}
	r.flush()
	return r.items
}

type renderer struct {
	items       []Item
	tools       map[string]int
	sourceTools map[string][]int
	pending     int
	pendingMsg  string
}

func (r *renderer) flush() {
	r.pending = -1
	r.pendingMsg = ""
}

func (r *renderer) appendAssistantText(ev parsedEvent, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if r.pending >= 0 && r.pendingMsg == ev.MessageID && ev.MessageID != "" {
		r.items[r.pending].Text += "\n\n" + text
		return
	}
	r.flush()
	r.items = append(r.items, Item{
		Kind:      "message",
		Role:      "assistant",
		Text:      text,
		Offset:    ev.Offset,
		Timestamp: ev.Timestamp,
	})
	r.pending = len(r.items) - 1
	r.pendingMsg = ev.MessageID
}

func (r *renderer) user(ev parsedEvent) {
	var hasResult bool
	for _, b := range ev.Blocks {
		if b.Type == "tool_result" {
			hasResult = true
		}
	}
	if hasResult {
		for _, b := range ev.Blocks {
			if b.Type == "tool_result" {
				r.attachResult(ev, b)
			}
		}
		return
	}
	if !isHumanPrompt(ev) {
		return
	}
	text, hasImage := humanText(ev)
	if hasImage {
		text = strings.TrimSpace(text + "\n\n（图片）")
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	r.flush()
	r.items = append(r.items, Item{
		Kind:      "message",
		Role:      "user",
		Text:      text,
		Offset:    ev.Offset,
		Timestamp: ev.Timestamp,
	})
}

func (r *renderer) assistant(ev parsedEvent) {
	if ev.HasText && len(ev.Blocks) == 0 {
		r.appendAssistantText(ev, ev.Text)
		return
	}
	for _, b := range ev.Blocks {
		switch b.Type {
		case "text":
			r.appendAssistantText(ev, b.Text)
		case "thinking":
			if strings.TrimSpace(b.Thinking) == "" {
				continue
			}
			r.flush()
			r.items = append(r.items, Item{
				Kind:      "thinking",
				Text:      capNotice(b.Thinking),
				Offset:    ev.Offset,
				Timestamp: ev.Timestamp,
			})
		case "tool_use":
			r.flush()
			r.addTool(ev, b)
		}
	}
}

func (r *renderer) system(ev parsedEvent) {
	var text, level string
	switch ev.Subtype {
	case "compact_boundary":
		text, level = "对话已压缩", "info"
	case "local_command":
		text = strings.TrimSpace(stripANSI(ev.SystemText))
		level = "info"
		if text == "" {
			text = "已执行命令"
		}
	case "informational":
		text = capNotice(ev.SystemText)
		if ev.Level == "warning" {
			level = "error"
		} else {
			level = "info"
		}
	default:
		return
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	r.flush()
	r.items = append(r.items, Item{
		Kind:      "notice",
		Text:      text,
		Level:     level,
		Offset:    ev.Offset,
		Timestamp: ev.Timestamp,
	})
}

func (r *renderer) addTool(ev parsedEvent, b block) {
	input, inputCut := capInput(b.Input)
	item := Item{
		ID:        b.ID,
		Kind:      "tool",
		Name:      b.Name,
		Input:     input,
		Status:    "running",
		Truncated: inputCut,
		Offset:    ev.Offset,
		Timestamp: ev.Timestamp,
	}
	switch b.Name {
	case "TodoWrite":
		var v struct {
			Todos []Todo `json:"todos"`
		}
		if json.Unmarshal(b.Input, &v) == nil {
			item.Todos = v.Todos
		}
	case "ExitPlanMode":
		var v struct {
			Plan string `json:"plan"`
		}
		if json.Unmarshal(b.Input, &v) == nil {
			item.Plan = capNotice(v.Plan)
		}
	case "Agent", "Task":
		item.Agent = agentFromInput(b.Input)
	}
	r.items = append(r.items, item)
	idx := len(r.items) - 1
	if b.ID != "" {
		r.tools[b.ID] = idx
	}
	if ev.UUID != "" {
		r.sourceTools[ev.UUID] = append(r.sourceTools[ev.UUID], idx)
	}
}

func (r *renderer) attachResult(ev parsedEvent, b block) {
	idx, ok := r.tools[b.ToolUseID]
	if !ok && ev.SourceToolAssistantUUID != "" {
		if candidates := r.sourceTools[ev.SourceToolAssistantUUID]; len(candidates) == 1 {
			idx, ok = candidates[0], true
		}
	}
	if !ok {
		// Defensive: a result with no tool_use still gets a card rather than
		// disappearing or being shown as a user message.
		r.flush()
		text, trunc := capText(blockContentText(b.Content), MaxResultBytes)
		item := Item{
			ID:        b.ToolUseID,
			Kind:      "tool",
			Name:      "unknown",
			Status:    "ok",
			Result:    text,
			Truncated: trunc,
			Offset:    ev.Offset,
			Timestamp: ev.Timestamp,
		}
		if b.IsError != nil && *b.IsError {
			item.Status = "error"
		}
		r.items = append(r.items, item)
		return
	}

	it := &r.items[idx]
	text := resultText(it.Name, blockContentText(b.Content), ev.ToolUseResult)
	it.Result, _ = capText(text, MaxResultBytes)
	if it.Result != "" && len(text) > MaxResultBytes {
		it.Truncated = true
	}
	it.Status = "ok"
	if b.IsError != nil && *b.IsError {
		it.Status = "error"
	}
	if p := parsePermission(ev.PermissionDecision); p != nil {
		it.Permission = p
		if p.Decision == "reject" {
			it.Status = "error"
		}
	}
	if d := parseDiff(ev.ToolUseResult); d != nil {
		if d.FilePath == "" {
			d.FilePath = inputFilePath(it.Input)
		}
		it.Diff = d
		if d.Truncated {
			it.Truncated = true
		}
	}
	if len(it.Todos) == 0 {
		it.Todos = todosFromResult(ev.ToolUseResult)
	}
	if it.Plan == "" {
		it.Plan = planFromResult(ev.ToolUseResult)
	}
	if it.Agent != nil {
		mergeAgentResult(it.Agent, ev.ToolUseResult)
	} else if isAgentName(it.Name) {
		it.Agent = agentFromResult(ev.ToolUseResult)
	}
}

func isHumanPrompt(ev parsedEvent) bool {
	if ev.IsMeta || ev.TurnCompanion || ev.IsCompactSummary || ev.IsVisibleInTranscriptOnly || ev.QueueTranscriptOnly {
		return false
	}
	if ev.OriginKind != "" && ev.OriginKind != "human" {
		return false
	}
	for _, b := range ev.Blocks {
		if b.Type == "tool_result" {
			return false
		}
	}
	return true
}

func humanText(ev parsedEvent) (string, bool) {
	if ev.HasText {
		return ev.Text, false
	}
	var parts []string
	hasImage := false
	for _, b := range ev.Blocks {
		switch b.Type {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				parts = append(parts, b.Text)
			}
		case "image":
			hasImage = true
		}
	}
	return strings.Join(parts, "\n\n"), hasImage
}

func blockContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw)
	}
	var parts []string
	for _, b := range blocks {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "image":
			// Never inline the base64 source.
			parts = append(parts, "（图片）")
		case "tool_reference":
			parts = append(parts, "[tool: "+b.Name+"]")
		}
	}
	return strings.Join(parts, "\n")
}

func resultText(name, fallback string, raw json.RawMessage) string {
	if len(raw) == 0 || name != "Bash" {
		return fallback
	}
	var v struct {
		Stdout      string `json:"stdout"`
		Stderr      string `json:"stderr"`
		Interrupted bool   `json:"interrupted"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return fallback
	}
	var parts []string
	if v.Stdout != "" {
		parts = append(parts, v.Stdout)
	}
	if v.Stderr != "" {
		parts = append(parts, "[stderr]\n"+v.Stderr)
	}
	if v.Interrupted {
		parts = append(parts, "[已中断]")
	}
	if len(parts) == 0 {
		return fallback
	}
	return strings.Join(parts, "\n")
}

func parsePermission(raw json.RawMessage) *Permission {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	var p Permission
	if json.Unmarshal(raw, &p) != nil || p.Decision == "" {
		return nil
	}
	return &p
}

func parseDiff(raw json.RawMessage) *Diff {
	if len(raw) == 0 {
		return nil
	}
	var v struct {
		FilePath        string `json:"filePath"`
		StructuredPatch []Hunk `json:"structuredPatch"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	if len(v.StructuredPatch) == 0 && v.FilePath == "" {
		return nil
	}
	d := &Diff{FilePath: v.FilePath, Hunks: []Hunk{}}
	count := 0
	for _, h := range v.StructuredPatch {
		if count >= MaxDiffLines {
			d.Truncated = true
			break
		}
		remain := MaxDiffLines - count
		if len(h.Lines) > remain {
			h.Lines = h.Lines[:remain]
			d.Truncated = true
		}
		count += len(h.Lines)
		d.Hunks = append(d.Hunks, h)
	}
	return d
}

func inputFilePath(raw json.RawMessage) string {
	var v struct {
		FilePath string `json:"file_path"`
	}
	if json.Unmarshal(raw, &v) == nil {
		return v.FilePath
	}
	return ""
}

func todosFromResult(raw json.RawMessage) []Todo {
	if len(raw) == 0 {
		return nil
	}
	var v struct {
		NewTodos []Todo `json:"newTodos"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v.NewTodos
}

func planFromResult(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var v struct {
		Plan string `json:"plan"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return ""
	}
	return capNotice(v.Plan)
}

func isAgentName(name string) bool {
	return name == "Agent" || name == "Task"
}

func agentFromInput(raw json.RawMessage) *Agent {
	var v struct {
		Description  string `json:"description"`
		SubagentType string `json:"subagent_type"`
		Model        string `json:"model"`
		Prompt       string `json:"prompt"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	a := &Agent{
		Description:  v.Description,
		SubagentType: v.SubagentType,
		Model:        v.Model,
		Prompt:       capNotice(v.Prompt),
	}
	if a.Description == "" && a.Prompt == "" && a.SubagentType == "" && a.Model == "" {
		return nil
	}
	return a
}

func agentFromResult(raw json.RawMessage) *Agent {
	if len(raw) == 0 {
		return nil
	}
	var v struct {
		AgentID       string `json:"agentId"`
		Description   string `json:"description"`
		ResolvedModel string `json:"resolvedModel"`
		Status        string `json:"status"`
		Prompt        string `json:"prompt"`
		IsAsync       bool   `json:"isAsync"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	a := &Agent{
		Description: v.Description,
		Model:       v.ResolvedModel,
		AgentID:     v.AgentID,
		Status:      v.Status,
		Prompt:      capNotice(v.Prompt),
		Async:       v.IsAsync,
	}
	if a.AgentID == "" && a.Description == "" && a.Prompt == "" {
		return nil
	}
	return a
}

func mergeAgentResult(a *Agent, raw json.RawMessage) {
	got := agentFromResult(raw)
	if got == nil {
		return
	}
	if got.AgentID != "" {
		a.AgentID = got.AgentID
	}
	if got.Description != "" {
		a.Description = got.Description
	}
	if got.Model != "" {
		a.Model = got.Model
	}
	if got.Status != "" {
		a.Status = got.Status
	}
	if got.Prompt != "" {
		a.Prompt = got.Prompt
	}
	if got.Async {
		a.Async = true
	}
}

func capText(s string, limit int) (string, bool) {
	if len(s) <= limit {
		return s, false
	}
	cut := limit
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "\n…（内容已截断）", true
}

func utf8Start(b byte) bool {
	return b&0xC0 != 0x80
}

func capNotice(s string) string {
	out, _ := capText(s, MaxResultBytes)
	return out
}

// stripANSI removes terminal escape sequences from local-command output so
// progress bars and colors do not leak into the Timeline.
var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07]*(\x07|\x1b\\)|\x1b[@-_]`)

func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

// capInput shrinks a tool input object: long string values are shortened, and
// if the object is still too large it collapses to a placeholder.
func capInput(raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 || len(raw) <= MaxInputBytes {
		return raw, false
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return json.RawMessage(`{"_truncated":true}`), true
	}
	v = truncateJSON(v, maxInputStringBytes)
	out, err := json.Marshal(v)
	if err != nil || len(out) > MaxInputBytes {
		return json.RawMessage(`{"_truncated":true}`), true
	}
	return out, true
}

func truncateJSON(v any, limit int) any {
	switch x := v.(type) {
	case string:
		return capString(x, limit)
	case []any:
		for i := range x {
			x[i] = truncateJSON(x[i], limit)
		}
		return x
	case map[string]any:
		for k := range x {
			x[k] = truncateJSON(x[k], limit)
		}
		return x
	default:
		return v
	}
}

func capString(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
