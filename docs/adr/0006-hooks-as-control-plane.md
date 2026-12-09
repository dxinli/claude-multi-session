# hooks 作为权限与事件控制面

**状态**：已接受。

交互式 TUI 会运行 hooks，但没有本地 API 可以从外部向运行中的 TUI 发送 prompt 或回答权限弹窗；`--permission-prompts host` 只在 `--print` 下可用。因此把 hooks 作为唯一的本地控制通道。

决定：为每个托管 Session 生成一份 0600 的 per-session settings 文件，用 `--settings` 注入指向本机 Go 服务的 HTTP hooks。

- `PermissionRequest` 生成网页权限卡片，返回 allow/deny；返回 allow/deny 时 TUI 原生弹窗不出现。
- `PreToolUse` 只做快速审计，不在其中等待用户决策。
- `UserPromptSubmit`、`PostToolUse` / `PostToolUseFailure`、`Stop`、`SubagentStop`、`SessionEnd` 驱动 Timeline 的实时事件。
- 失败策略 fail-open：hook 超时或服务不可用，回落到 TUI 原生权限流，网页提示去终端处理。
- MVP 卡片动作只有：允许一次、拒绝、去终端处理；不做“记住规则”。
- workspace trust 未建立时，界面提示“请先在终端接受信任”，不自动写全局配置。
- 禁用 `--bare` 与 `--safe-mode`，它们会关闭 hooks；token 放在 hook URL 路径，不放命令行。

## 考虑过的选项

- **SDK host 权限协议**：只存在于 print/SDK 会话，无法用于 TUI。
- **tmux `send-keys` 模拟权限弹窗按键**：依赖屏幕状态，脆弱且不可测。
- **Remote Control**：走 claude.ai，不是自托管。

## 后果

- 权限等待期间 TUI 会阻塞在 hook spinner 上，需要设置 `statusMessage` 与合理的超时（默认 600 秒）。
- hooks 与用户/项目已有 hooks 合并，无法只屏蔽别人的；用户的 deny 优先于我们的 allow。
- 服务长时间不可用会退化为终端审批，手机端此时只能通过 Terminal pane 操作。
- hooks 以完整用户权限执行；per-session settings 与 hook 端点必须视为敏感资产。