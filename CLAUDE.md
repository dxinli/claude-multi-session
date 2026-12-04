# claude-multi-session

面向 Claude Code CLI 的 TUI 优先多会话管理器，经 Tailscale 提供给浏览器。

## 工作流程

### ticket、分支与 PR

- 一个 ticket 对应一个 PR，分支为 `feat/<issue>-<英文短横线 slug>`。不直接在 `main` 上提交。
- ticket 串行推进，按 issue 编号。后一个 ticket 从**上一个未合并 ticket 的分支**开分支，形成栈；PR 基线指向父分支（堆叠 PR），改基按栈底到栈顶处理。
- 实现完成、测试通过后，**直接推送分支并开 PR**，无需再询问。PR 开成 Ready 状态，正文写 `Closes #<issue>`、依赖的父 PR、以及验证证据；失败的测试或跳过的步骤如实写出。
- **绝不合并 PR**，也不启用自动合并。用户使用 **merge commit**；父 PR 合入后，子 PR 用普通 `git rebase main` 改基即可（merge commit 保留历史，不会产生重复 diff）。
- issue 在合入 `main` 时关闭。PR 先合入父分支不关 issue；不手动提前关闭，不改成 `Refs`。#2、规则文档提交 `d503083` 是规则生效前的一次性例外。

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
