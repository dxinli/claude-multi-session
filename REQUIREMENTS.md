# 需求：claude-multi-session

> 状态：草案。基于几轮讨论和已记录的决策，见 `GLOSSARY.md` 与 `docs/adr/`。
> 日期：2026-12-04。

## 目标

让一个人通过 Windows 或手机上的浏览器、经 Tailscale，在 WSL 里使用真正的 Claude Code **TUI**，包括 `/ship`、`/steward` 这类 **Interactive Command**，并且能管理多个位于不同 **Working Directory** 的命名 **Session**。

## 非目标

- 聊天时间线，或由 SDK 驱动的对话页作为主界面（见 ADR 0002）。
- 桌面应用（Wails、MyGo）进入 MVP（见 ADR 0003）。
- 其他 CLI（codex、gemini、grok）。一个 **Session** 只运行 `claude`（见 ADR 0004）。
- 文件浏览与编辑、git 面板、通知、多用户、多主机、会话录制、全文搜索。
- 任务看板的列表视图、甘特图、附件、`taskctl` 式 CLI、自动认领与 Git branch/worktree 自动化。
- 替换或修改 `claude-code-ui`；它作为独立工具保留。

## 用户与界面

- 一名操作者：用户本人，在自己的机器上。
- 客户端：同一 Tailscale 网络中的 Windows 浏览器和手机浏览器。
- 服务是运行在 WSL 主机上的单个 Go 二进制。

## 功能需求

### 会话

- R1. 操作者可以列出全部 **Session**，显示 **Session Name**、**Working Directory**、**Session State** 和最后一次输出的时间。
- R2. 操作者可以从允许的目录根中选择 **Working Directory** 创建 **Session**，也可以输入一个存在且为目录的绝对路径。
- R3. **Session Name** 默认取目录名，可编辑；在存活的 **Session** 中唯一，重名时追加数字后缀。
- R4. 操作者可以重命名、重启、关闭 **Session**。
- R5. 没有浏览器连接时 **Session** 保持存活；服务重启后依然存活。
- R6. `claude` 进程退出后，**Session State** 变为 `exited`；**Session** 留在列表里并保留最后的 **Live Output**，可以重启或关闭。
- R7. 重启默认用 `claude --resume <Claude Session ID>` 接回同一对话，也提供“新对话”。
- R8. 超过 7 天的 `exited` **Session** 自动删除；操作者可以随时关闭任意 **Session**。

### 任务看板

- R18. 未选 **Session** 时主区默认显示 **Task Board**；标题栏可在「会话 / 任务」之间切换。看板不再显示会话观察卡片。
- R19. 操作者可以创建 **Project**（名称、任务前缀、工作目录、README）并在项目间切换；任务编号为 `<前缀>-<n>`。
- R20. 操作者可以创建、编辑、删除 **Task**，字段包括标题、描述、七种 **Task Status**、优先级、标签、负责人、起止日期、父任务、阻塞任务与分支；看板按状态分七列，支持跨列拖拽。
- R21. **Task** 详情显示活动时间线与评论；描述、评论和项目 README 支持 Markdown（含表格），不支持 mermaid。
- R22. 每次任务更新都带 **Task Version**；两个窗口冲突时后写入方收到 409 并刷新，不静默覆盖。
- R23. 任务可以「在会话中打开」：聚焦存活的 **Linked Session**、提示重启已退出的会话，或按项目工作目录新建 Session；不自动改任务状态或切分支。

### 终端

- R9. 一次 **Attach** 在浏览器终端里显示 **TUI**，颜色、Unicode、光标和滚屏都正确。
- R10. **Attach** 的键盘输入到达 **TUI**；**Terminal Size** 跟随浏览器窗口。
- R11. 新的 **Attach** 先收到 **Replay**（最近的 **Live Output**），再收到实时输出；断线后浏览器以最多 30 秒的退避重连，清屏后重新回放。
- R12. 允许对同一 **Session** 多次 **Attach**；最新的 **Terminal Size** 生效。
- R13. 在 **TUI** 中输入 `/shi` 能补全出 `/ship` 和 `/steward`，且两者都能运行（整套设计的验收）。

### 服务

- R14. 服务监听可配置端口，默认 4281；端口被占用时停止运行，并打印包含平台检查命令与 WSL 镜像网络注意事项的错误。它不会静默换端口。
- R15. 访问需要配置文件（权限 0600）中的 token；浏览器提交一次后获得 HttpOnly cookie。MVP 不做 TLS；Tailscale 提供加密与可达性。
- R16. systemd user unit 在开机时启动服务，并在没有交互式登录时保持运行（linger）。
- R17. 服务显示已安装的 `claude` 版本，并可执行 `claude update`；运行中的 **Session** 重启后才使用新版本。

## 质量要求

- Q1. 桌面宽度下界面清晰舒适：会话列表、标签页、适配窗口的终端；主题与字号可调。
- Q2. 手机浏览器能加载页面并操作终端，至少能输入与滚动；提供发送 Escape、Tab、方向键和 Ctrl 的屏幕按键栏。
- Q3. 代码为 Go，并含会话生命周期、回放路径和端口错误的测试。

## 验收

- A1. 从 Windows 浏览器经 Tailscale，在项目目录中新建的 **Session** 显示 **TUI**；`/ship` 与 `/steward` 出现在补全中并能启动；会话由 tmux 支撑，页面刷新和服务重启后依然存在。
- A2. 手机上同一页面能读取输出并输入；按键栏能发送 Escape、Tab 和 Ctrl。
- A3. 端口被占用时产生 R14 所述的清晰错误。
- A4. 浏览器默认落在 **Task Board**；创建项目与任务、跨列拖拽、评论、Markdown 表格与版本冲突提示可用；手机宽度下看板列横向滚动，页面本身没有横向溢出。
