# 问题追踪：GitHub

本仓库的 issue 和 spec 位于 `dxinli/claude-multi-session` 的 GitHub Issues。所有操作使用 `gh` CLI。

## 约定

- **创建 issue**：`gh issue create --title "..." --body "..."`。多行正文使用 heredoc。
- **读取 issue**：`gh issue view <number> --json number,title,body,labels,comments`。
- **列出 issue**：`gh issue list --state open --json number,title,body,labels,comments --jq '[.[] | {number, title, body, labels: [.labels[].name], comments: [.comments[].body]}]'`，配合合适的 `--label` 和 `--state` 过滤。
- **设为父 issue 的子 issue**：`gh issue create --parent <parent> ...`，或事后 `gh issue edit <parent> --add-sub-issue <child>`（`gh` 2.94+）。旧版 `gh`：`gh api --method POST repos/<owner>/<repo>/issues/<parent>/sub_issues -F sub_issue_id=<child-db-id>`（数据库 id，见下面的**阻塞**）。不支持 sub-issue 时，在子 issue 正文顶部写 `Part of #<parent>`。
- **阻塞**：GitHub 的**原生 issue 依赖**，是标准且 UI 可见的表示。用 `gh issue create --blocked-by <n>,<n> ...` 或 `gh issue edit <child> --add-blocked-by <blocker>` 添加边（`gh` 2.94+）。旧版 `gh`：`gh api --method POST repos/<owner>/<repo>/issues/<child>/dependencies/blocked_by -F issue_id=<blocker-db-id>`，其中 `<blocker-db-id>` 是阻塞者的数字**数据库 id**（`gh api repos/<owner>/<repo>/issues/<n> --jq .id`，**不是** `#number` 或 `node_id`）。不支持依赖时，退回在子 issue 正文顶部写 `Blocked by: #<n>, #<n>`。所有阻塞者都关闭时，ticket 才算解除阻塞。
- **统计未关闭的阻塞者**：`gh api repos/<owner>/<repo>/issues/<n> --jq .issue_dependencies_summary.blocked_by`（只算未关闭的；0 表示可开始）。`gh issue view <n> --json blockedBy` 也会列出已关闭的阻塞者，需过滤：`--jq '[.blockedBy.nodes[] | select(.state == "OPEN")] | length'`。
- **评论 issue**：`gh issue comment <number> --body "..."`
- **添加 / 移除标签**：`gh issue edit <number> --add-label "..."` / `--remove-label "..."`
- **关闭**：先 `gh issue comment <number> --body "..."` 写说明，再 `gh issue close <number>`。对已关闭的 issue，`gh issue close --comment` 会丢弃评论但仍以 0 退出。

在克隆目录中运行时，`gh` 会从 `git remote -v` 推断仓库。

只把 issue 提交到用户自己的仓库。除非用户拥有 `mattpocock/skills`（这些 skill 的来源），否则绝不提交到那里。在 fork 中 `gh` 可能默认指向上游父仓库，所以每个会话首次 `gh issue create` 前，用 `gh repo view --json nameWithOwner` 检查目标；如果不是用户的仓库，与用户确认。

## PR 作为分诊面

**PR 作为请求面：否。** _（如果本仓库把外部 PR 当作功能请求，改为 `yes`；`/triage` 会读取此标记。）_

设为 `yes` 时，PR 与 issue 走相同的标签和状态，使用对应的 `gh pr` 命令：

- **读取 PR**：`gh pr view <number>`，然后 `gh pr view <number> --comments`（非 TTY 下 `--comments` 只打印评论，不打印正文），以及 `gh pr diff <number>` 取 diff。
- **列出待分诊的外部 PR**：`gh api --paginate 'repos/{owner}/{repo}/pulls?state=open' --jq '.[] | select(.author_association | IN("OWNER","MEMBER","COLLABORATOR") | not) | {number, title, author: .user.login, author_association, labels: [.labels[].name]}'`。
- **评论 / 加标签 / 关闭**：`gh pr comment`、`gh pr edit --add-label`/`--remove-label`、`gh pr close`。

GitHub 的 issue 与 PR 共用编号，所以裸 `#42` 可能是其中之一：用 `gh pr view 42` 判断，失败再 `gh issue view 42`。

## 当 skill 说“发布到问题追踪器”

创建一个 GitHub issue。

## 当 skill 说“获取相关 ticket”

按上面的**读取 issue**操作。

## 寻路操作

供 `/wayfinder` 使用。**地图**是一个 issue，**子** issue 作为 ticket。

- **地图**：一个带 `wayfinder:map` 标签的 issue，正文包含 Notes / 已有决策 / 迷雾。`gh issue create --label wayfinder:map`。
- **子 ticket**：作为 GitHub sub-issue 挂到地图下（见**设为父 issue 的子 issue**）。不支持 sub-issue 时，把子 issue 加入地图正文的任务列表，并在子 issue 正文顶部写 `Part of #<map>`。标签：`wayfinder:<type>`（`research`/`prototype`/`grilling`/`task`）。被认领后分配给执行的开发者。
- **阻塞**：见约定中的**阻塞**。
- **前沿查询**：列出地图的未关闭子 issue（`gh issue list --state open`，限定在地图的 sub-issue / 任务列表内），去掉有未关闭阻塞者（见**统计未关闭的阻塞者**，或正文 `Blocked by` 行中未关闭的 issue）或有 assignee 的；按地图顺序第一个胜出。
- **认领**：`gh issue edit <n> --add-assignee @me`，是会话的第一次写操作。
- **解决**：`gh issue comment <n> --body "<答案>"`，然后 `gh issue close <n>`，再把上下文指针（要点 + 链接）追加到地图的“已有决策”。
