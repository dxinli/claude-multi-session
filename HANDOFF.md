# 交接：claude-multi-session

> 给下一位 agent。日期：2026-12-04。项目目录：`/home/sakura/code/project/claude-multi-session`。

## 目标

一个多会话管理器，其 harness 是**未经修改的 Claude Code CLI**。用户需要完整的交互式 CLI 功能，尤其是 `/ship` 和 `/steward`，以及多会话管理（列出、新建、附着、保活、重连），可从 Windows 浏览器经 Tailscale 使用，项目、git、CLI 都在 WSL 内。

## 已确认的事实（已验证，不要重新推导）

- `claude-code-ui` 通过 Agent SDK 驱动会话：`claude --output-format stream-json --input-format stream-json`（见 `packages/daemon/src/claude-engine.ts`，`CLAUDE_CODE_ENTRYPOINT=sdk-ts`）。在该模式下，CLI **自身**会隐藏仅交互式命令。
- 在 SDK 模式下验证（同一二进制 `/home/sakura/.local/bin/claude`，2.1.336）：
  - `/help` → `/help isn't available in this environment.`
  - `/steward` → `Claude Code's built-in /steward doesn't start in this kind of session. Run claude in a terminal, and type it there.`
  - `system/init` 的 `skills`/`slash_commands` 列表从不包含 `ship`/`steward`。
- 在真实 TUI 中验证（`tmux new -d ... /home/sakura/.local/bin/claude`，输入 `/shi`）：补全列表显示 `/ship` 和 `/steward (ship:steward)`。所以缺失的功能是**会话类型**的函数，不是 CLI 版本或 SDK 版本。
- 结论：新工具**必须**通过 PTY（tmux）运行真实 TUI，而不是 SDK/stream-json。

## 约束与环境

- Windows：浏览器 + Tailscale。WSL：项目、git、`~/.claude`、CLI。WSL2 已开启**镜像网络**（`.wslconfig`：`networkingMode=Mirrored`）。
- 已知 WSL 坑：Windows 可能在某个 WSL 侧看似空闲的端口上报 `EADDRINUSE`——镜像网络在 Windows 侧留下的端口保留。4280 曾这样命中；Windows 绑定测试对 4280/4290/4291/4295 失败，而 `netstat` 看不到。缓解：端口可配置，`EADDRINUSE` 错误要写明平台侧的进程检查命令，优先使用专用端口（例如 4281+）。
- 用户**不懂 TypeScript**；偏好 Go。已安装 Go 1.27.4。WSL 已安装 `tmux 3.4`。`ttyd` 未安装（apt 候选 1.7.4）。`gotty` 未安装。

## 建议的技术方向

- **Go web 服务**（单二进制，WSL 侧）：`net/http` + `go:embed` 前端，`creack/pty`，`gorilla/websocket`（或 `coder/websocket`），`os/exec` 驱动 tmux。
- **前端**：普通 JS + xterm.js（UMD/script 标签）。不用 TypeScript，不用 Node 构建链。
- **模型**：一个 web 会话 = 一个在选定 cwd 中运行 `claude` 的 tmux 会话。Go 通过 PTY 附着并转发字节到 WebSocket；浏览器断开后 tmux 会话仍存活；列表 = `tmux ls`；支持新建/附着/杀死/调整尺寸/重连。
- **不可行**：Fyne/Gio（没有终端控件），SDK/stream-json（丢失交互式命令）。Wails 可行（Go + WebView + 同一套 HTML/xterm.js），但多 2–3 天且损害手机/远程访问；只在确实要桌面时考虑。

## 已调研的候选（不要重新调研）

- `claude-deck`（tmux + xterm，2 星）——架构正确，成熟度低。
- `agent-os`（18 星；tmux 终端页 + SDK 聊天）——终端页保留 harness，聊天页没有。
- `slopus/happy`（约 25k 星；本地模式包装真实 CLI，远程模式用 SDK）——只有本地/终端模式保留 `/ship`；Web/手机远程会丢失。
- `BlooAI/vibe-kanban`（约 29k 星）与 `sugyan/claude-code-webui`（约 1k 星）——都使用 `--output-format=stream-json`；无法满足。
- 零开发兜底：`ttyd` + `tmux`（数小时），UI 朴素。

## 工作量估算（Go web 形态）

Spike 0.5 天 → MVP 2–3 天 → 可用 3–5 天 → 稳定约 2 周。Wails 桌面 +2–3 天。

## 下一步（下一会话应做的）

1. 在 `/home/sakura/code/project/claude-multi-session` 创建项目。
2. Spike：Go 服务 + WebSocket + PTY 附着到 `tmux new -d -s <name> -c <cwd> 'claude'`；最小 HTML + xterm.js；从 Windows 浏览器确认 TUI 中出现 `/ship` 和 `/steward`。
3. 然后添加：从 `tmux ls` 读取会话列表，新建/附着/杀死、调整尺寸、重连、鉴权 token、端口可配置且 `EADDRINUSE` 有明确报错。

## 给下一位 agent 的建议 skill

- `idea-bakery`——如果用户想先细化需求/PRD，把交接转成结构化需求。
- `grill-with-docs`——压力测试需求，把决策/ADR 写进项目文档。
- `writing-for-agents`——为新 Go 项目写 AGENTS.md/CLAUDE.md。
- `codebase-design` / `domain-modeling`——设计 Go 包边界与术语（session、tmux session、attach、PTY）。
- `tdd`——为 Go 包。
- `webapp-testing`——针对运行中的 Go 服务验证 xterm.js 页面。
- `run`——启动并截图 Go 应用。
- `shadcn`——只有用户以后要设计感前端时才用；spike 不用。

## 观察到的用户偏好

- 要真实 harness；拒绝基于 skill 的变通和 SDK 聊天 UI。
- 偏好 Go；不喜欢 TypeScript 构建链。
- 在意：多会话、本地 `claude` CLI 自动更新、Windows/WSL/Tailscale 部署、清晰的端口冲突错误。
