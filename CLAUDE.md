# claude-multi-session

面向 Claude Code CLI 的 TUI 优先多会话管理器，经 Tailscale 提供给浏览器。

## 工作流程

### ticket、分支与 PR

- 一个 ticket 对应一个 PR，分支为 `feat/<issue>-<英文短横线 slug>`。不直接在 `main` 上提交。
- 分支默认从 `main` 的当前提交开出，PR 基线为 `main`。开工顺序由 GitHub 依赖图决定，不按 issue 编号串行；没有未关闭阻塞者的 ticket 可以并行推进。
- 只有 ticket 正文明确声明对另一个未合并 ticket 的**代码依赖**（必须在其新接口或新行为之上工作）时，才从那个 ticket 的分支开分支，形成一层堆叠；此时 PR 基线指向父分支，正文列出父 PR。依赖边或“下一个编号”本身不算代码依赖。
- 并行 ticket 合并顺序不限。后合并的一方若与 `main` 冲突，用普通 `git rebase main` 改基并手工解决冲突；用户使用 **merge commit**，保留历史，不会产生重复 diff。堆叠 PR 的父 PR 合入后，同样 `git rebase main` 改基。
- 实现完成、测试通过后，**直接推送分支并开 PR**，无需再询问。PR 开成 Ready 状态，正文写 `Closes #<issue>`、堆叠时的父 PR、以及验证证据；失败的测试或跳过的步骤如实写出。
- **绝不合并 PR**，也不启用自动合并。
- issue 在合入 `main` 时关闭。堆叠 PR 先合入父分支不关 issue；不手动提前关闭，不改成 `Refs`。#2、规则文档提交 `d503083` 是规则生效前的一次性例外。
- 并行的 ticket 若都需要真实运行服务做手工验收，各自使用独立实例：不同端口、独立 `StateDir`、独立 tmux socket，避免两个管理器互相看见或收养对方的 Session。实例隔离参数（`-socket`、`-state-dir`）由 #8、#9 补齐；在此之前手工验收串行进行。

### commit 层次

- commit 按**可运行的垂直增量**切分：每个 commit 都要能 `go build`，最好能 `go test`；一个 ticket 通常 3–6 个 commit，不为层（config/tmux/session/server/web）单独建 commit。
- 顺序：约束类文档（如需）第一个 commit → 各垂直增量 → 行为说明类文档（DESIGN/OPERATIONS）最后一个 commit。
- 测试与它所断言的行为在同一个 commit；跨增量的边界测试放在打通整条路径的那个 commit 里。
- 第三方资产（例如 `web/vendor/`）单独一个 `chore(vendor):` commit。
- 格式：`type(scope): 中文摘要`，`type` 为 `feat/fix/test/docs/refactor/chore`，`scope` 为 `config/tmux/session/claude/server/web/docs/vendor`；正文写做了什么、为什么、怎么验证，脚注 `Refs #<ticket>`。唯一例外：开 PR 时用 `Closes #<issue>` 让合入 `main` 自动关闭 issue。
- commit 计划写在对应 issue 的评论里；PR 正文只列实际 commit 与验证证据。

### 验收边界

- 自动化测试不启动真实 `claude`（见 `docs/DESIGN.md` §15）；真实 TUI 的 Interactive Command 只做手工验收。
- 验收 `/ship`、`/steward` 时只输入 `/shi` 确认补全列表出现两者，不执行它们；执行会产生提交、推送和长时间监视等副作用。

## Agent skills

### 问题追踪

issue 与 ticket 位于 `dxinli/claude-multi-session` 的 GitHub Issues。见 `docs/agents/issue-tracker.md`。

### 分诊标签

直接使用五个标准标签。见 `docs/agents/triage-labels.md`。

### 领域文档

单上下文：根目录的 `GLOSSARY.md` 与 `docs/adr/` 下的 ADR。见 `docs/agents/domain.md`。
