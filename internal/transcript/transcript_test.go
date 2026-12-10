package transcript

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	normalSessionID   = "11111111-1111-4111-8111-111111111111"
	parallelSessionID = "22222222-2222-4222-8222-222222222222"
	rewindSessionID   = "33333333-3333-4333-8333-333333333333"
	partialSessionID  = "55555555-5555-4555-8555-555555555555"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("testdata", name)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return path
}

func readOK(t *testing.T, path string, limit int, before int64) Timeline {
	t.Helper()
	tl, err := Read(path, limit, before)
	if err != nil {
		t.Fatalf("Read(%s): %v", path, err)
	}
	if tl.Unavailable {
		t.Fatalf("Read(%s) unavailable: %s", path, tl.Reason)
	}
	return tl
}

// TestEncodeProjectDir covers the escaping rule: every UTF-16 code unit outside
// [A-Za-z0-9] becomes '-', including each half of a non-BMP emoji.
func TestEncodeProjectDir(t *testing.T) {
	cases := map[string]string{
		"/home/sakura/code/project/claude-multi-session": "-home-sakura-code-project-claude-multi-session",
		"/tmp/cms/under_score/A b.v1":                    "-tmp-cms-under-score-A-b-v1",
		"/tmp/cms-enc2/中文_🙂/A b":                         "-tmp-cms-enc2-------A-b",
		"relative/path":                                  "relative-path",
	}
	for in, want := range cases {
		if got := EncodeProjectDir(in); got != want {
			t.Errorf("EncodeProjectDir(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestReadNormalTranscript checks the common case: human prompts, assistant
// text and thinking, and tool calls whose results are paired by tool_use_id.
// Tool results never appear as their own items, permission decisions ride on
// the tool card, and metadata noise stays out of the Timeline.
func TestReadNormalTranscript(t *testing.T) {
	tl := readOK(t, fixture(t, "normal.jsonl"), 0, 0)

	if tl.SessionID != normalSessionID {
		t.Fatalf("sessionId = %q, want %q", tl.SessionID, normalSessionID)
	}
	if tl.Cwd != "/work/demo-wt" {
		t.Fatalf("cwd = %q, want the relocated cwd", tl.Cwd)
	}
	if tl.UpdatedAt.IsZero() {
		t.Fatal("updatedAt is zero; the page uses it to tell whether the file changed")
	}
	if tl.HasMore {
		t.Fatal("hasMore = true for a short transcript")
	}
	if tl.Before != 0 {
		t.Fatalf("before = %d, want 0 when there is no older page", tl.Before)
	}

	wantKinds := []string{"message", "thinking", "message", "tool", "tool", "tool", "tool", "tool", "message", "message", "notice"}
	if len(tl.Items) != len(wantKinds) {
		t.Fatalf("got %d items, want %d: %+v", len(tl.Items), len(wantKinds), tl.Items)
	}
	for i, want := range wantKinds {
		if tl.Items[i].Kind != want {
			t.Errorf("item %d kind = %q, want %q", i, tl.Items[i].Kind, want)
		}
	}

	// Human prompt, thinking, assistant text.
	if it := tl.Items[0]; it.Role != "user" || it.Text != "请检查构建" {
		t.Errorf("item 0 = %+v, want the human prompt", it)
	}
	if it := tl.Items[1]; it.Text != "先看看目录" {
		t.Errorf("thinking item = %+v", it)
	}
	if it := tl.Items[2]; it.Role != "assistant" || it.Text != "我来运行测试。" {
		t.Errorf("assistant text item = %+v", it)
	}

	// Bash with an accepted permission decision and its stdout.
	bash := tl.Items[3]
	if bash.Name != "Bash" || bash.Status != "ok" {
		t.Errorf("Bash item = %+v, want an ok tool card", bash)
	}
	if !strings.Contains(bash.Result, "ok  all") {
		t.Errorf("Bash result = %q, want stdout", bash.Result)
	}
	if bash.Permission == nil || bash.Permission.Decision != "accept" || bash.Permission.Source != "config" {
		t.Errorf("Bash permission = %+v, want accept/config", bash.Permission)
	}
	var bashInput struct{ Command string }
	if err := json.Unmarshal(bash.Input, &bashInput); err != nil || bashInput.Command != "go test ./..." {
		t.Errorf("Bash input = %s (%v)", bash.Input, err)
	}

	// Rejected tool: error status and the rejection source.
	rejected := tl.Items[4]
	if rejected.Name != "Bash" || rejected.Status != "error" {
		t.Errorf("rejected item = %+v, want an error tool card", rejected)
	}
	if rejected.Permission == nil || rejected.Permission.Decision != "reject" || rejected.Permission.Source != "user_reject" {
		t.Errorf("rejected permission = %+v", rejected.Permission)
	}

	// TodoWrite keeps the todo list.
	todos := tl.Items[5]
	if todos.Name != "TodoWrite" || len(todos.Todos) != 1 || todos.Todos[0].Status != "completed" {
		t.Errorf("TodoWrite item = %+v", todos)
	}

	// Edit carries a renderable unified diff.
	edit := tl.Items[6]
	if edit.Name != "Edit" || edit.Status != "ok" || edit.Diff == nil {
		t.Fatalf("Edit item = %+v, want a diff", edit)
	}
	if edit.Diff.FilePath != "/work/demo/main.go" {
		t.Errorf("diff filePath = %q", edit.Diff.FilePath)
	}
	if len(edit.Diff.Hunks) != 1 || len(edit.Diff.Hunks[0].Lines) != 2 || edit.Diff.Hunks[0].Lines[0] != "-a" {
		t.Errorf("diff hunks = %+v", edit.Diff.Hunks)
	}

	// ExitPlanMode keeps the plan markdown.
	plan := tl.Items[7]
	if plan.Name != "ExitPlanMode" || !strings.Contains(plan.Plan, "跑测试") {
		t.Errorf("plan item = %+v", plan)
	}

	// The image prompt shows a placeholder, never the base64 payload.
	image := tl.Items[9]
	if image.Role != "user" || !strings.Contains(image.Text, "这张图") || !strings.Contains(image.Text, "图片") {
		t.Errorf("image prompt = %+v", image)
	}
	if strings.Contains(image.Text, "AAAABBBBCCCC") {
		t.Errorf("image prompt leaked base64: %q", image.Text)
	}

	// A warning becomes an expanded error notice.
	notice := tl.Items[10]
	if notice.Level != "error" || !strings.Contains(notice.Text, "磁盘空间不足") {
		t.Errorf("notice = %+v", notice)
	}

	for _, it := range tl.Items {
		if strings.Contains(it.Text, "内部噪声") || strings.Contains(it.Text, "sidechain") || strings.Contains(it.Text, "file contents") {
			t.Errorf("noise leaked into the Timeline: %+v", it)
		}
	}
}

// TestReadParallelToolResults checks fan-out/fan-in: two tool calls in one
// assistant message, and the parent chain only names the first result. Both
// results still attach to their cards.
func TestReadParallelToolResults(t *testing.T) {
	tl := readOK(t, fixture(t, "parallel.jsonl"), 0, 0)
	if len(tl.Items) != 6 {
		t.Fatalf("got %d items: %+v", len(tl.Items), tl.Items)
	}
	if it := tl.Items[0]; it.Role != "user" || it.Text != "并行" {
		t.Errorf("item 0 = %+v", it)
	}
	if it := tl.Items[1]; it.Role != "assistant" || it.Text != "开始" {
		t.Errorf("item 1 = %+v", it)
	}
	if it := tl.Items[2]; it.Name != "Bash" || it.Status != "ok" || !strings.Contains(it.Result, "out1") {
		t.Errorf("Bash card = %+v", it)
	}
	if it := tl.Items[3]; it.Name != "Read" || it.Status != "ok" || !strings.Contains(it.Result, "read text") {
		t.Errorf("Read card = %+v", it)
	}
	if it := tl.Items[4]; it.Role != "assistant" || it.Text != "都完成" {
		t.Errorf("item 4 = %+v", it)
	}
	if it := tl.Items[5]; it.Role != "user" || it.Text != "谢谢" {
		t.Errorf("item 5 = %+v", it)
	}
}

// TestReadRewindShowsActiveBranch checks that an abandoned fork stays out of
// the Timeline: both human prompts are roots, and only the last branch is
// reachable from the final event.
func TestReadRewindShowsActiveBranch(t *testing.T) {
	tl := readOK(t, fixture(t, "rewind.jsonl"), 0, 0)
	if len(tl.Items) != 2 {
		t.Fatalf("got %d items: %+v", len(tl.Items), tl.Items)
	}
	if it := tl.Items[0]; it.Text != "第二版" {
		t.Errorf("item 0 = %+v, want the replacement prompt", it)
	}
	if it := tl.Items[1]; it.Text != "第二版回答" {
		t.Errorf("item 1 = %+v, want the replacement answer", it)
	}
	for _, it := range tl.Items {
		if strings.Contains(it.Text, "第一版") {
			t.Errorf("rewound branch leaked: %+v", it)
		}
	}
}

// TestReadToleratesTruncatedFinalLine checks a live append that stopped
// mid-line: the complete prefix renders and the partial JSON is ignored.
func TestReadToleratesTruncatedFinalLine(t *testing.T) {
	tl := readOK(t, fixture(t, "partial.jsonl"), 0, 0)
	if len(tl.Items) != 2 {
		t.Fatalf("got %d items: %+v", len(tl.Items), tl.Items)
	}
	if tl.Items[0].Text != "完整问题" || tl.Items[1].Text != "完整回答" {
		t.Fatalf("items = %+v", tl.Items)
	}
}

func TestBuildMissingTranscriptIsPending(t *testing.T) {
	tl := Build(Options{
		ProjectsDir: t.TempDir(),
		Cwd:         "/work/missing",
		SessionID:   "44444444-4444-4444-8444-444444444444",
	})
	if tl.Unavailable {
		t.Fatalf("Timeline = %+v, want pending instead of unavailable", tl)
	}
	if !tl.Pending {
		t.Fatalf("Timeline = %+v, want pending", tl)
	}
	if tl.Reason == "" || strings.Contains(tl.Reason, "找不到") {
		t.Fatalf("pending reason = %q, want a friendly empty-state text", tl.Reason)
	}
	if len(tl.Items) != 0 {
		t.Fatalf("items = %+v, want none", tl.Items)
	}
}

func TestBuildWithoutClaudeSessionIDIsUnavailable(t *testing.T) {
	tl := Build(Options{ProjectsDir: t.TempDir(), Cwd: "/work/x"})
	if !tl.Unavailable {
		t.Fatalf("Timeline = %+v, want unavailable", tl)
	}
	for _, want := range []string{"收养", "终端", "新对话"} {
		if !strings.Contains(tl.Reason, want) {
			t.Fatalf("reason = %q, want it to mention %q", tl.Reason, want)
		}
	}
}

// TestLocateFallsBackToOtherProjectDir covers a transcript moved by /cd or a
// worktree: the encoded cwd directory does not hold it, but another project
// directory does.
func TestLocateFallsBackToOtherProjectDir(t *testing.T) {
	projects := t.TempDir()
	want := filepath.Join(projects, "-home-sakura-code-other", "66666666-6666-4666-8666-666666666666.jsonl")
	if err := os.MkdirAll(filepath.Dir(want), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Locate(projects, "/home/sakura/code/project", "66666666-6666-4666-8666-666666666666")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("Locate = %q, want %q", got, want)
	}
}

// TestReadPaginatesByByteOffset checks the cursor: pages move backwards
// through the file, never overlap, and cover every item exactly once.
func TestReadPaginatesByByteOffset(t *testing.T) {
	path := writeSyntheticTranscript(t, 250)

	first := readOK(t, path, 100, 0)
	if len(first.Items) != 100 {
		t.Fatalf("first page has %d items, want 100", len(first.Items))
	}
	if !first.HasMore || first.Before <= 0 {
		t.Fatalf("first page hasMore=%v before=%d, want another page", first.HasMore, first.Before)
	}
	if first.Items[0].Text != "问 201" || first.Items[99].Text != "答 250" {
		t.Fatalf("first page boundaries = %q..%q", first.Items[0].Text, first.Items[99].Text)
	}

	var pages [][]Item
	page := first
	for {
		pages = append(pages, page.Items)
		if !page.HasMore {
			break
		}
		page = readOK(t, path, 100, page.Before)
	}
	// Pages arrive newest first; reassemble them oldest first.
	var all []Item
	for i := len(pages) - 1; i >= 0; i-- {
		all = append(all, pages[i]...)
	}
	if len(all) != 500 {
		t.Fatalf("paginated %d items, want 500", len(all))
	}
	seen := make(map[int64]bool, len(all))
	for i, it := range all {
		if seen[it.Offset] {
			t.Fatalf("offset %d appears twice in the pages", it.Offset)
		}
		seen[it.Offset] = true
		if i > 0 && all[i-1].Offset >= it.Offset {
			t.Fatalf("items are not oldest-to-newest at %d: %d then %d", i, all[i-1].Offset, it.Offset)
		}
	}
	if all[0].Text != "问 1" || all[len(all)-1].Text != "答 250" {
		t.Fatalf("page union = %q..%q", all[0].Text, all[len(all)-1].Text)
	}

	// The limit is clamped to DefaultLimit / MaxLimit.
	if got := readOK(t, path, 0, 0); len(got.Items) != DefaultLimit {
		t.Fatalf("limit 0 returned %d items, want %d", len(got.Items), DefaultLimit)
	}
	if got := readOK(t, path, 5000, 0); len(got.Items) != MaxLimit {
		t.Fatalf("limit 5000 returned %d items, want %d", len(got.Items), MaxLimit)
	}
}

func writeSyntheticTranscript(t *testing.T, pairs int) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "synthetic.jsonl")
	var b strings.Builder
	parent := "null"
	for i := 1; i <= pairs; i++ {
		uid := fmt.Sprintf("u%d", i)
		aid := fmt.Sprintf("a%d", i)
		fmt.Fprintf(&b, `{"type":"user","uuid":%q,"parentUuid":%s,"sessionId":"synthetic","cwd":"/work/synthetic","message":{"role":"user","content":"问 %d"}}`+"\n", uid, parent, i)
		fmt.Fprintf(&b, `{"type":"assistant","uuid":%q,"parentUuid":%q,"sessionId":"synthetic","cwd":"/work/synthetic","message":{"id":"m%d","role":"assistant","content":[{"type":"text","text":"答 %d"}]}}`+"\n", aid, uid, i, i)
		parent = fmt.Sprintf("%q", aid)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestReadCapsLargeResultsAndDiffs checks the payload caps: a huge tool result
// and a huge diff are truncated and flagged, so one runaway command cannot
// blow up the timeline response.
func TestReadCapsLargeResultsAndDiffs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "large.jsonl")

	big := strings.Repeat("x", MaxResultBytes*3)
	hunks := make([]string, 0, MaxDiffLines*2)
	for i := 0; i < MaxDiffLines*2; i++ {
		hunks = append(hunks, fmt.Sprintf(
			`{"oldStart":%d,"oldLines":1,"newStart":%d,"newLines":1,"lines":["-line %d","+line %d"]}`,
			i+1, i+1, i, i))
	}
	patch := "[" + strings.Join(hunks, ",") + "]"

	var b strings.Builder
	b.WriteString(`{"type":"user","uuid":"u1","parentUuid":null,"sessionId":"large","cwd":"/work/large","message":{"role":"user","content":"大输出"}}` + "\n")
	b.WriteString(`{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":"large","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"tb","name":"Bash","input":{"command":"big"}}]}}` + "\n")
	fmt.Fprintf(&b, `{"type":"user","uuid":"r1","parentUuid":"a1","sessionId":"large","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tb","content":%q}]},"toolUseResult":{"stdout":%q,"stderr":""}}`+"\n", big, big)
	b.WriteString(`{"type":"assistant","uuid":"a2","parentUuid":"r1","sessionId":"large","message":{"id":"m2","role":"assistant","content":[{"type":"tool_use","id":"te","name":"Edit","input":{"file_path":"/work/large/f.go"}}]}}` + "\n")
	fmt.Fprintf(&b, `{"type":"user","uuid":"r2","parentUuid":"a2","sessionId":"large","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"te","content":"updated"}]},"toolUseResult":{"filePath":"/work/large/f.go","structuredPatch":%s}}`+"\n", patch)
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}

	tl := readOK(t, path, 0, 0)
	if len(tl.Items) != 3 {
		t.Fatalf("got %d items: %+v", len(tl.Items), tl.Items)
	}
	bash := tl.Items[1]
	if !bash.Truncated {
		t.Fatal("large Bash result is not flagged as truncated")
	}
	if len(bash.Result) > MaxResultBytes+128 {
		t.Fatalf("Bash result is %d bytes, want it capped near %d", len(bash.Result), MaxResultBytes)
	}
	edit := tl.Items[2]
	if edit.Diff == nil || !edit.Diff.Truncated {
		t.Fatalf("large diff = %+v, want it flagged as truncated", edit.Diff)
	}
	lines := 0
	for _, h := range edit.Diff.Hunks {
		lines += len(h.Lines)
	}
	if lines > MaxDiffLines {
		t.Fatalf("diff has %d lines, want at most %d", lines, MaxDiffLines)
	}
}

// TestPaginateKeepsLineGroupsTogether reproduces a boundary that used to cut
// through several items sharing one source-line Offset: the middle group was
// returned by neither page.
func TestPaginateKeepsLineGroupsTogether(t *testing.T) {
	items := make([]Item, 9)
	for i := range items {
		items[i] = Item{Kind: "notice", Text: fmt.Sprintf("i%d", i), Offset: int64(i / 3)}
	}

	newest, hasMore, next := paginate(items, 4, 0)
	if len(newest) != 6 {
		t.Fatalf("newest page has %d items, want the whole offset-1 group plus offset-2: %+v", len(newest), newest)
	}
	if !hasMore || next != 1 {
		t.Fatalf("newest page hasMore=%v next=%d, want true/1", hasMore, next)
	}
	if newest[0].Text != "i3" || newest[len(newest)-1].Text != "i8" {
		t.Fatalf("newest page boundaries = %q..%q", newest[0].Text, newest[len(newest)-1].Text)
	}

	older, olderMore, olderNext := paginate(items, 4, next)
	if len(older) != 3 {
		t.Fatalf("older page has %d items, want the offset-0 group: %+v", len(older), older)
	}
	if olderMore || olderNext != 0 {
		t.Fatalf("older page hasMore=%v next=%d, want false/0", olderMore, olderNext)
	}

	seen := make(map[string]bool)
	for _, it := range append(append([]Item{}, newest...), older...) {
		seen[it.Text] = true
	}
	if len(seen) != len(items) {
		t.Fatalf("pages cover %d of %d items: %v", len(seen), len(items), seen)
	}
}

// TestReadPaginationDoesNotSplitOneLine drives the same bug through Read with a
// real assistant line that emits text, thinking and tool_use at one offset.
func TestReadPaginationDoesNotSplitOneLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "line-groups.jsonl")
	lines := []string{
		`{"type":"user","uuid":"u1","parentUuid":null,"sessionId":"line-groups","cwd":"/work/line","message":{"role":"user","content":"问"}}`,
		`{"type":"assistant","uuid":"a1","parentUuid":"u1","sessionId":"line-groups","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"答"},{"type":"thinking","thinking":"想"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"x"}}]}}`,
		`{"type":"assistant","uuid":"a2","parentUuid":"a1","sessionId":"line-groups","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"结束"}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	first := readOK(t, path, 3, 0)
	if len(first.Items) != 4 {
		t.Fatalf("newest page has %d items, want text+thinking+tool+end: %+v", len(first.Items), first.Items)
	}
	if first.Items[0].Text != "答" {
		t.Fatalf("newest page starts with %+v, want the line's text block first", first.Items[0])
	}
	if !first.HasMore || first.Before <= 0 {
		t.Fatalf("newest page hasMore=%v before=%d, want an older page", first.HasMore, first.Before)
	}

	older := readOK(t, path, 3, first.Before)
	if len(older.Items) != 1 || older.Items[0].Text != "问" {
		t.Fatalf("older page = %+v, want the user prompt only", older.Items)
	}
	if older.HasMore {
		t.Fatal("older page reports more items after the file start")
	}
	if total := len(first.Items) + len(older.Items); total != 5 {
		t.Fatalf("pages cover %d items, want 5", total)
	}
}

// TestMergeLiveFoldsAHookResultIntoItsTranscriptCard checks the reconciliation
// rule: a PreToolUse/PostToolUse pair must not add a second card when the
// Transcript already has the tool_use, and the hook result must update the
// existing card while the Transcript keeps its richer fields.
func TestMergeLiveFoldsAHookResultIntoItsTranscriptCard(t *testing.T) {
	history := []Item{
		{Kind: "message", Role: "user", Text: "跑测试", Offset: 0},
		{Kind: "tool", ID: "toolu_bash", Name: "Bash", Status: "running", Offset: 100,
			Input: json.RawMessage(`{"command":"go test"}`), Diff: &Diff{FilePath: "/a"}},
	}
	live := []Item{
		{Kind: "tool", ID: "toolu_bash", Name: "Bash", Status: "ok", Result: "ok all", Offset: 999},
		{Kind: "tool", ID: "toolu_new", Name: "Read", Status: "running", Offset: 1000},
	}
	items, extra := MergeLive(history, live)
	if len(items) != 2 {
		t.Fatalf("items = %d, want the two history entries", len(items))
	}
	got := items[1]
	if got.Status != "ok" || got.Result != "ok all" {
		t.Fatalf("merged card = %+v, want the completion from the hook", got)
	}
	if got.Diff == nil || got.Diff.FilePath != "/a" {
		t.Fatalf("merged card lost the Transcript diff: %+v", got)
	}
	if len(extra) != 1 || extra[0].ID != "toolu_new" {
		t.Fatalf("extra = %+v, want only the new tool", extra)
	}
	// The input history slice must not be mutated in place.
	if history[1].Status != "running" {
		t.Fatalf("MergeLive mutated its history argument: %+v", history[1])
	}
}

// TestMergeLiveKeepsAFinalTranscriptStatus checks that a stale running event
// cannot reopen a completed card.
func TestMergeLiveKeepsAFinalTranscriptStatus(t *testing.T) {
	history := []Item{{Kind: "tool", ID: "toolu_1", Name: "Bash", Status: "ok", Result: "done", Offset: 1}}
	live := []Item{{Kind: "tool", ID: "toolu_1", Name: "Bash", Status: "running", Offset: 2}}
	items, extra := MergeLive(history, live)
	if len(extra) != 0 {
		t.Fatalf("extra = %+v, want none", extra)
	}
	if items[0].Status != "ok" || items[0].Result != "done" {
		t.Fatalf("card = %+v, want the final Transcript state", items[0])
	}
}

// TestMergeLiveDedupesUserPromptsByText checks the prompt mirror: the hook
// fires before the Transcript is written, so a prompt already present by text
// must not appear twice.
func TestMergeLiveDedupesUserPromptsByText(t *testing.T) {
	history := []Item{{Kind: "message", Role: "user", Text: "请检查构建", Offset: 0}}
	live := []Item{
		{Kind: "message", Role: "user", Text: " 请检查构建 ", Offset: 10},
		{Kind: "message", Role: "user", Text: "新的请求", Offset: 20},
	}
	_, extra := MergeLive(history, live)
	if len(extra) != 1 || extra[0].Text != "新的请求" {
		t.Fatalf("extra = %+v, want only the new prompt", extra)
	}
}

func TestMergeLiveOrdersExtraByOffset(t *testing.T) {
	live := []Item{
		{Kind: "message", Role: "user", Text: "第二", Offset: 20},
		{Kind: "notice", Text: "第一", Offset: 10},
	}
	_, extra := MergeLive(nil, live)
	if len(extra) != 2 || extra[0].Offset != 10 || extra[1].Offset != 20 {
		t.Fatalf("extra = %+v, want ascending offsets", extra)
	}
}

// TestReadReportsComposerMetadata checks that the newest model, permission mode
// and prompt token count reach the Composer. ContextTokens is the last
// assistant turn's input plus both cache counters; output tokens are not part
// of the next prompt.
func TestReadReportsComposerMetadata(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "meta.jsonl")
	lines := []string{
		`{"type":"user","sessionId":"meta-session","cwd":"/work/meta","permissionMode":"auto","message":{"role":"user","content":"hi"}}`,
		`{"type":"assistant","message":{"role":"assistant","model":"deepseek-ai/DeepSeek-V4.1-Flash","content":[{"type":"text","text":"hello"}],"usage":{"input_tokens":254,"cache_creation_input_tokens":10,"cache_read_input_tokens":241920,"output_tokens":305}}}`,
		`{"type":"api-request","params":{"model":"deepseek-ai/DeepSeek-V4.1-Flash","betas":["context-1m-2025-08-07"]}}`,
		`{"type":"user","permissionMode":"plan","message":{"role":"user","content":"next"}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tl, err := Read(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tl.Model != "deepseek-ai/DeepSeek-V4.1-Flash" {
		t.Errorf("model = %q", tl.Model)
	}
	if tl.PermissionMode != "plan" {
		t.Errorf("permissionMode = %q, want the newest mode", tl.PermissionMode)
	}
	if want := 254 + 10 + 241920; tl.ContextTokens != want {
		t.Errorf("contextTokens = %d, want %d", tl.ContextTokens, want)
	}
	if tl.ContextWindow != 1_000_000 {
		t.Errorf("contextWindow = %d, want 1000000 from the context-1m beta", tl.ContextWindow)
	}
}

// TestReadResetsContextTokensAfterClear covers the CLI version that keeps the
// Session ID and transcript: the cleared turn's usage must not stay in the
// Composer meter, and the first assistant turn of the new conversation wins
// once it is written.
func TestReadResetsContextTokensAfterClear(t *testing.T) {
	assistant := func(tokens int) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"role":"assistant","model":"m","content":[{"type":"text","text":"ok"}],"usage":{"input_tokens":%d}}}`, tokens)
	}
	const clear = `{"type":"user","message":{"role":"user","content":"<command-name>/clear</command-name>\n            <command-message>clear</command-message>"}}`
	cases := []struct {
		name  string
		lines []string
		want  int
	}{
		{"clear after a turn", []string{assistant(420), clear}, 0},
		{"turn after clear", []string{assistant(420), clear, assistant(30)}, 30},
	}
	for _, c := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, "clear.jsonl")
		if err := os.WriteFile(path, []byte(strings.Join(c.lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tl, err := Read(path, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if tl.ContextTokens != c.want {
			t.Errorf("%s: contextTokens = %d, want %d", c.name, tl.ContextTokens, c.want)
		}
	}
}

// TestContextWindowFallsBackToModel checks that a recognizable Claude model
// without the beta gets 200k, while an unknown third-party model reports 0 so
// the page does not invent a percentage.
func TestContextWindowFallsBackToModel(t *testing.T) {
	cases := []struct {
		name   string
		params string
		want   int
	}{
		{"claude model", `{"model":"claude-sonnet-4-5","betas":[]}`, 200_000},
		{"1m alias", `{"model":"claude-sonnet-4-5[1m]","betas":[]}`, 1_000_000},
		{"unknown", `{"model":"acme-llm","betas":[]}`, 0},
		{"beta wins", `{"model":"acme-llm","betas":["context-1m-2025-08-07"]}`, 1_000_000},
	}
	for _, c := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, c.name+".jsonl")
		line := `{"type":"api-request","params":` + c.params + `}`
		if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		tl, err := Read(path, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if tl.ContextWindow != c.want {
			t.Errorf("%s: contextWindow = %d, want %d", c.name, tl.ContextWindow, c.want)
		}
	}
}
