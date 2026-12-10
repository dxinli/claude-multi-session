# 终端优先：会话主视图是全页 TUI，Timeline 退出主界面

**状态**：已接受。取代 ADR-0005。2026-12-10 由 #66 部分修订：恢复只读右栏（changes / files / graph），并加入独立 Shell 的 terminal 标签页；Timeline 与总览仍退出主界面。2026-12-10 由 #70 / ADR-0008 部分取代：Composer 暂停，TUI 原生输入与只读图片条接替。

ADR-0002 曾决定“浏览器是包住真实 TUI 的一层外壳”，ADR-0005 又把主界面改成 Timeline、终端降为逃生口。实际使用中 Timeline 与终端显示的是同一段对话，维护两条渲染路径没有带来足够价值；Timeline 也无法把图片或其他富输入交给 TUI。现在把主界面交还给终端。

决定：

- 选中 **Managed Session** 后，主区直接是常驻的全页 xterm（真实 `claude` TUI），不再需要先点“终端”才出现。
- **Composer** 停靠在终端下方，作为增强输入区；文本仍经 **Attach PTY** 写入 TUI。输出区（xterm）与输入区（composer）在视觉上分开。
- 移除总览与右侧 `changes` / `files` / `graph` 面板；侧栏用于切换会话，标题栏标签页保留。
- **Timeline** 不再渲染。`/api/sessions/{id}/timeline` 仍保留，只用于读取 composer 的模型、权限模式与上下文用量；hooks 控制面继续提供权限卡片、**Activity** 与“需要你”状态。
- 引擎不变：仍是 tmux + `claude` TUI，不新增 SDK / stream-json 会话；`/ship`、`/steward` 等 **Interactive Command** 仍在真实 TUI 中运行。

## 考虑过的选项

- **Timeline 与终端并列**：两套渲染同一对话，信息重复，且富输入仍要落到 PTY；维护成本高于收益。
- **全量转向 SDK**：能原生内嵌图片与富文本，但会丢掉 TUI 的交互式权限、Interactive Command 与后台 watch，和 ADR-0002 的核心判断冲突。
- **只保留裸 xterm，不做 composer**：手机端输入体验差，也无法提供 Markdown 快捷输入与图片路径注入。

## 后果

- 终端是唯一的事实来源；Timeline 与终端短暂不一致的问题消失。
- 每次切换会话都要正确重连 WebSocket、重放 scrollback、重新 fit，终端尺寸随 composer 高度变化。
- 权限卡片移到终端与 composer 之间的固定区域，不能遮住输入。
- 总览移除后，最近关闭的记录改在侧栏提供恢复入口。#66 按需要恢复了右栏：它是只读的文件 / Git / 提交图视图与独立 Shell 终端的标签页（Session 终端仍只在会话标签里进入），不恢复 Timeline；窄屏下为抽屉。
- 图片输入走 composer 上传 + 路径注入（见后续 ticket），不在 TUI 中伪造图片内容块。
