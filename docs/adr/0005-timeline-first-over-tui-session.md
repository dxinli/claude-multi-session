# 时间线优先，运行在同一个 TUI Session 上

**状态**：已接受。取代 ADR-0002。

ADR-0002 曾判断聊天时间线必然意味着另一种 SDK Mode 会话。hooks 与 Transcript 的能力改变了这个前提：实时事件可以由 hooks 提供，历史与重连可以由 Transcript 回填，两者都不要求换引擎。

决定：主界面是 **Timeline**（消息、Tool Card、Markdown），数据来源分两路——实时来自会话 hooks 事件，历史与重连来自 **Transcript**；终端降为 Terminal pane，是逃生口而非主界面。Timeline 运行在现有的 tmux + TUI Session 上，不新增 SDK Mode 会话。Observed Session 只读渲染 Timeline，可通过显式 `--resume` 转成托管会话。

## 考虑过的选项

- **全量转向 SDK**：控制面更干净，但 SDK Mode 隐藏 `/ship`、`/steward`，后台会话也不启动 watch，直接丢掉项目的核心能力。
- **同时维护 TUI 与独立的 SDK 聊天模式**：同一个 Working Directory 会出现两套对话，用户的工作流被分裂。
- **维持终端为唯一主界面**：无法提供可扫读的多会话总览与手机端体验。

## 后果

- Timeline 与终端是两条独立数据路径，允许短暂不一致；终端仍是事实上的逃生口。
- Transcript 异步写入，不能当实时总线；实时 UI 必须依赖 hooks。
- 权限交互依赖 ADR-0006 的控制面；没有它时 Timeline 只读，权限回落到终端。
- 外部会话只能只读，不能直接输入。