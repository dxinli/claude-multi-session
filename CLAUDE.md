# claude-multi-session

面向 Claude Code CLI 的 TUI 优先多会话管理器，经 Tailscale 提供给浏览器。

## 工作流程

- 在功能分支上实现 ticket，不直接在 `main` 上提交。
- 实现完成、测试通过后，**直接推送分支并开 PR**，无需再询问。PR 正文引用对应 issue（`Closes #<n>`）。
- **绝不合并 PR**，也不启用自动合并。合并由用户决定。
- 在 PR 中写明验证证据；失败的测试或跳过的步骤要如实写出。

## Agent skills

### 问题追踪

issue 与 ticket 位于 `dxinli/claude-multi-session` 的 GitHub Issues。见 `docs/agents/issue-tracker.md`。

### 分诊标签

直接使用五个标准标签。见 `docs/agents/triage-labels.md`。

### 领域文档

单上下文：根目录的 `GLOSSARY.md` 与 `docs/adr/` 下的 ADR。见 `docs/agents/domain.md`。
