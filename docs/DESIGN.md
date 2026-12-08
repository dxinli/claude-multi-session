# 设计：claude-multi-session

> 状态：草案。与 `REQUIREMENTS.md`、`GLOSSARY.md` 和 `docs/adr/` 配套。
> 日期：2026-12-04。

## 1. 形态

一个 Go 二进制运行在 WSL 主机上。它通过 HTTP 提供一个内嵌页面，并为每次 **Attach** 提供一个 WebSocket。

```
浏览器（Timeline + xterm.js）
   │  HTTP：会话列表/总览、Timeline、Prompt Box、新建/重命名/重启/关闭、版本/更新
   │  WS：  终端 input ↓，output/scrollback ↑
   ▼
Go 服务 ── tmux (-L cms) ── pane ── claude (TUI)
   │            ▲
   │            └── pipe-pane ── FIFO ── Live Output
   ├── Attach PTY（键盘输入，输出被丢弃）
   └── Transcript（~/.claude/projects/<encoded-cwd>/<id>.jsonl）── Timeline
```

每个 **Session** 拥有：

- 一个稳定 Session ID（UUID），用于 tmux 会话名 `cms_<id>`；
- 一个 **Claude Session ID**（UUID），作为 `--session-id` 传入，`--resume` 时使用；
- 私有 socket `cms` 上的一个 tmux 会话；
- 指向该 tmux 会话的一个 **Attach PTY**；
- 一个承载 **Live Output** 的 `pipe-pane` FIFO；
- 一个 1 MiB 的 **Live Output** 环形缓冲区，用于 **Replay**；
- 一个由 **Claude Session ID** 定位的 **Transcript**，用于渲染 **Timeline**；
- 零个或多个 **Attach** 订阅者。

**Timeline** 与终端是两条独立的数据路径（ADR-0005）：Timeline 读 Transcript，终端读 **Live Output**。托管会话的 Prompt Box 走一条最小的 HTTP 输入端点，写入同一个 **Attach PTY**。

## 2. 为什么是这个形态

- **TUI** 是唯一拥有 **Interactive Command** 的界面（ADR 0002）。
- tmux 让 **Session** 在浏览器关闭和服务重启后存活（ADR 0001）。
- **Attach PTY** 是唯一写入路径；从 `pipe-pane` 读取 **Live Output**，避开 tmux 向已连接客户端发送屏幕差分时会丢内容的问题。
- 每个 **Session** 一个 **Attach PTY**，再向所有 **Attach** 客户端扇出，避免多个 tmux 客户端争抢 **Terminal Size**。
- 浏览器页面是普通 JS + xterm.js，内嵌在二进制里；没有 Node 构建链（ADR 0003）。
- 一个 **Session** 只运行 `claude`（ADR 0004）；元数据保留 `tool` 字段供以后使用。

## 3. 包划分

```
cmd/cms/main.go            参数、装配、优雅关闭
internal/config            配置文件、token 生成、roots、projectsDir
internal/tmux              socket "cms" 上的命令封装；不含策略
internal/session           Manager、Session、环形缓冲、元数据、生命周期
internal/transcript        定位/解析/分页 Transcript，生成 Timeline 视图模型
internal/claude            版本、更新、二进制路径解析
internal/server            HTTP 处理器、鉴权、WebSocket
web/                       内嵌页面（index.html、app.js、style.css、vendor）
```

`internal/tmux` 是薄适配层：执行命令、解析输出。`internal/session` 拥有策略与状态，并把 Timeline 请求转给 `internal/transcript`。`internal/transcript` 是纯读取/解析层：接受项目目录、Working Directory 与 **Claude Session ID**，不依赖 tmux 或 HTTP。`internal/server` 拥有传输与鉴权。任何包都不导入 web 层。

## 4. 会话生命周期

```
create ──> running ──(首次 Attach)──> attached ──(最后一个 detach)──> running
              │                                                      │
              │ claude 退出                                          │ claude 退出
              ▼                                                      ▼
           exited <──────────────────────────────────────────────────┘
              │ 重启（恢复对话或新对话）
              └──> running
```

- `Session State` 在读取时推导：进程已死 → `exited`；否则订阅者 > 0 → `attached`；否则 `running`。
- 退出时用 `capture-pane -p -e` 把最后画面写入环形缓冲区（若缓冲区内容不多），记录退出码，保留元数据。
- 只有 `exited` 的 **Session** 可以重启；运行中返回 409。重启保留 Session ID、**Session Name**、**Working Directory** 与 **Terminal Size**，清空 **Replay** 与退出码，并先杀掉可能残留的旧 tmux 会话。默认 `--resume <Claude Session ID>` 接着原对话，“新对话”则换新的 **Claude Session ID**，从空对话开始。
- 定期清扫会删除超过 7 天的 `exited` **Session**；检测到退出时已杀掉 tmux 会话（dead pane），所以只剩元数据。

## 5. tmux 契约

Socket：`tmux -L cms`。配置文件：`~/.config/claude-multi-session/tmux.conf`，在 server 首次启动时用 `-f` 传入。

Server 选项（配置文件）：

```
set -s terminal-overrides ",xterm-256color:smcup@:rmcup@"
set -g history-limit 10000
set -g default-terminal "xterm-256color"
set -g focus-events on
```

`smcup@:rmcup@` 覆盖阻止 tmux 把外层终端切到备用屏，因此 xterm.js 保留本地滚屏。`focus-events` 把终端焦点报告转给 pane 里的 `claude`，否则它的 TUI 会打印一行提示要求打开该选项。

会话级选项，在 `new-session` 之后立即设置：

```
prefix None
prefix2 None
status off
mouse off
remain-on-exit on
focus-events on
window-size latest
```

适配层使用的命令：

| 用途 | 命令 |
| --- | --- |
| 创建 | `tmux -L cms -f <conf> new-session -d -s cms_<id> -c <cwd> -x 120 -y 36 <cmd>` |
| 存在 | `tmux -L cms has-session -t cms_<id>` |
| 附着 | `tmux -L cms attach-session -t cms_<id>`（在 `pty.StartWithSize` 下） |
| 管道 | `tmux -L cms pipe-pane -t cms_<id> -o 'exec cat > <fifo>'` |
| 取消管道 | `tmux -L cms pipe-pane -t cms_<id>` |
| 是否死亡 | `tmux -L cms display-message -t cms_<id> -p '#{window_width} #{window_height} #{pane_dead} #{pane_dead_status} #{pane_current_path}'` |
| 列表 | 先用 `tmux -L cms list-sessions -F '#{session_name}'` 取名字，再对每个会话执行上一行的命令 |
| 截图 | `tmux -L cms capture-pane -t cms_<id> -p -e` |
| 杀死 | `tmux -L cms kill-session -t cms_<id>` |
| 当前目录 | `tmux -L cms display-message -t cms_<id> -p '#{pane_current_path}'` |

**Terminal Size** 只有一个来源：**Attach PTY**。窗口为 `window-size latest`，跟随唯一的 attach 客户端；调整尺寸时用 `pty.Setsize` 改该 PTY，不调用 `resize-window`。

pane 命令构造为：

```
unset PATH; exec "$SHELL" -lic 'cd <cwd> && exec <claude> --session-id <ClaudeSessionID>'
```

每个参数都用 `internal/shell.Quote` 引用：结果嵌在 tmux 交给 `sh -c` 的命令字符串里，单引号写作 `'"'"'`。旧的 `'\''` 写法在这种语境中是字面量，而不是转义。

## 6. Attach PTY 与 Live Output

创建时和服务启动（重连）时：

1. 启动 tmux 会话（或确认其存活）。
2. 在状态目录下创建 FIFO，权限 0600。
3. 以 `O_RDWR | O_NONBLOCK` 打开 FIFO，然后清除 `O_NONBLOCK`，使读取端不会在启动时看到 EOF。
4. 启动 `pipe-pane` 把输出写入 FIFO。
5. 以最后一次已知的 **Terminal Size**，在 PTY 上启动 `tmux attach-session`；窗口随后跟随该客户端。
6. `readLoop`：读取 FIFO，追加到环形缓冲区，广播给订阅者。
7. `drainLoop`：读取 **Attach PTY** 并丢弃，使 tmux 不会因未读的 attach 客户端而阻塞。
8. 每 500 ms 轮询：`has-session`、`pane_dead`，以及 FIFO 读取端是否存活。FIFO 丢失或 attach 进程死亡时重连一次；连续失败则把 **Session** 标为 `exited`。

输入：**Attach** 消息写入 **Attach PTY**。调整尺寸：`pty.Setsize` 改 **Attach PTY**，窗口跟随。两者都按 **Session** 串行化。

服务启动时，对每个已持久化的 **Session**：

- tmux 会话存活 → 按上述重连，然后用 `capture-pane -p -e` 填充环形缓冲区，使 **Replay** 即使旧缓冲区已丢失也有内容；
- tmux 会话已死或不存在 → 标为 `exited`，保留元数据；已死的 pane 记录其退出码并杀掉遗留的 tmux 会话（`remain-on-exit` 会留下墓碑）；
- 名为 `cms_*` 但没有元数据的 tmux 会话 → 收养：读取 `pane_current_path`，用目录名生成名字（冲突时加后缀），创建元数据并记下原 tmux 名（`tmuxName`），再按上一行重连并回填 **Replay**；
- 最后按 §4 的 7 天规则清扫。

tmux server 无法查询时（例如 tmux 未安装），对账报错但不改动任何状态：否则一次瞬时失败会把仍在运行的 **Session** 全部标成退出。收养的 **Session** 没有 **Claude Session ID**（pane 里的进程不是本服务启的），所以“重启”无法恢复对话，“新对话”可以：`Restart` 拒绝 resume（`ErrNoConversation`，HTTP 400），页面隐藏收养会话的“重启”按钮。收养重连失败时保留对方的 tmux 会话，只把 **Session** 标为 `exited`。

## 7. WebSocket 协议

每次 **Attach** 一个 WebSocket，路径 `/api/ws?session=<Session ID>`。文本帧、JSON、终端字节用 base64。

服务端 → 客户端：

```json
{"type":"scrollback","data":"<base64 Live Output>"}
{"type":"output","data":"<base64>"}
{"type":"exit","exitCode":0,"live":true}
```

客户端 → 服务端：

```json
{"type":"input","data":"<base64>"}
{"type":"resize","cols":120,"rows":36}
```

规则：

- 接受连接时原子订阅：在同一把锁下注册通道并快照环形缓冲区，先发 `scrollback`，再流式发 `output`。
- 每帧最多合并 256 KiB 输出；合并后再 base64。
- 输入帧读取上限 64 KiB。
- 每 30 秒 ping；ping 超时则关闭。
- 订阅者通道带缓冲；慢客户端丢弃分块，而不是阻塞会话。它的下一次 **Replay** 会恢复最近的全部输出。
- Origin 必须等于请求主机；鉴权 cookie 必须有效。

## 8. HTTP API

除 `/api/login` 外，所有 `/api/` 路由都要求 cookie。

| 方法 | 路径 | 请求 / 结果 |
| --- | --- | --- |
| POST | `/api/login` | `{"token":"..."}` → 设置 cookie |
| GET | `/api/sessions` | Session info 列表 |
| POST | `/api/sessions` | `{"name?","cwd"}` → Session |
| PATCH | `/api/sessions/{id}` | `{"name"}` → Session；名字为空或已被未退出的 Session 占用时 400，不存在 404 |
| POST | `/api/sessions/{id}/restart` | `{"resume":bool}`，省略按 `true` → Session；未退出 409，不存在 404 |
| DELETE | `/api/sessions/{id}` | 关闭并移除 → 204；名字立即可复用 |
| GET | `/api/sessions/{id}/timeline?limit=&before=` | Timeline 视图模型；缺失 Transcript 仍 200；不存在 404 |
| POST | `/api/sessions/{id}/input` | `{"data":"<base64>"}` → 204；写入 Attach PTY；超过 64 KiB 413 |
| GET | `/api/roots` | `{"roots":[...]}`：配置中仍然存在的目录，仅供选择，不是沙箱 |
| GET | `/api/claude` | `{"version","path","error?"}`；版本不可用时仍为 200，带 `error` |
| POST | `/api/claude/update` | 执行 `claude update`：成功 `{"output","version"}`，失败 500 带 `output` 与 `error`，并发 409 |
| GET | `/api/ws?session={id}` | WebSocket 升级 |

Session info：`id`、`name`、`cwd`、`state`、`createdAt`、`lastOutputAt`、`exitCode?`、`cols`、`rows`、`adopted?`（`true` 表示收养会话）。

### Timeline

`GET /api/sessions/{id}/timeline` 用 Session 的 **Claude Session ID** 定位
`<projectsDir>/<encoded-cwd>/<claude-session-id>.jsonl`；定位失败时回退搜索每个项目目录（worktree/`/cd` 会移动文件）。返回：

```json
{
  "sessionId": "<Claude Session ID>",
  "cwd": "/path/in/transcript",
  "items": [ ... ],
  "hasMore": true,
  "before": 4658,
  "updatedAt": "2026-12-08T17:19:55Z",
  "unavailable": false,
  "reason": ""
}
```

- `items` 从旧到新排列，可直接渲染：`message`（`role` = user/assistant，`text` 为 Markdown）、`thinking`、`tool`（`name`、`input`、`result`、`status` = running/ok/error、`permission`、`diff`、`todos`、`agent`、`plan`）、`notice`（`level` = info/error）。每项带源行字节偏移 `offset` 与可选 `timestamp`。
- `tool_result` 按 `tool_use_id` 配对进 Tool Card，不单独成项；并行工具结果是兄弟节点，也会补入当前分支。
- 只展示从最新事件沿 `parentUuid` 可达的分支，回滚掉的旧分支不显示；`isMeta`、`isSidechain`、`turn_duration`、`attachment`、`api-request*` 等噪声不进入 Timeline。
- 上限：单条结果 32 KiB、diff 2000 行、tool input 64 KiB；超限时截断并置 `truncated`。图片只显示占位文字，不内嵌 base64。
- 分页以行首字节偏移为游标：默认 100、最大 500；不带 `before` 返回最新一页，`before` 为下一页（更旧）的游标。时间戳不参与排序或分页。
- Transcript 缺失、不可读或 Session 没有 **Claude Session ID** 时返回 200、空 `items`、`unavailable:true` 与 `reason`，不是 500。
- 只读：本 ticket 不接 hooks 实时事件；未加载更早页时，页面每 5 秒重新读最新一页并保留用户已展开的卡片。加载更早页后暂停自动刷新，重新选中会话恢复。

`POST /api/sessions/{id}/input` 是 Prompt Box 的输入通道，接受 base64 字节并写入 **Attach PTY**；解码后上限 64 KiB（与 WebSocket 输入帧一致），请求体上限 128 KiB。Session 未连接时返回 409。

## 9. 配置与状态

配置文件：`~/.config/claude-multi-session/config.json`，权限 0600。

```json
{
  "port": 4281,
  "token": "<首次运行时生成>",
  "roots": ["/home/sakura/code/project"],
  "claudePath": "/home/sakura/.local/bin/claude",
  "stateDir": "/home/sakura/.local/state/claude-multi-session",
  "projectsDir": "/home/sakura/.claude/projects"
}
```

- `token` 缺失时用 32 个随机字节生成。
- `claudePath` 可以为空：依次解析 `~/.local/bin/claude`、`PATH`。
- `projectsDir` 是 **Transcript** 的根目录，默认 `~/.claude/projects`；测试与隔离实例可以覆盖它。
- 状态文件 `<stateDir>/sessions.json` 保存 Session 元数据；写入是原子的（临时文件 + rename）。
- FIFO 位于 `<stateDir>/pipes/`。
- tmux 配置位于 `~/.config/claude-multi-session/tmux.conf`。

## 10. 前端

一个页面，普通 JS，无构建。默认是 **总览**；选中 **Session** 后进入 **Timeline**，终端降为可收起的 **Terminal pane**。两者共用侧栏与顶栏。

- **总览**（未选会话）：按 **需要你** / **运行中** / **最近结束** 分组展示 **Session** 卡片。当前规则：非零退出码进入“需要你”（hooks 权限卡片接入后扩展为等待审批），`running`/`attached` 进入“运行中”，其余 `exited` 进入“最近结束”。卡片显示状态点、名字、状态、**Working Directory**、最后输出时间，并提供重启/新对话/重命名/关闭。手机单列。
- **侧栏**：**Session** 按 **Working Directory** 分组，组头显示目录名与数量，悬停看完整路径；每行只保留重命名与关闭，重启/新对话在总览卡片与顶栏会话菜单里，保持行宽。手机收进带遮罩的抽屉。
- **Timeline**：消息从旧到新，用户与助手答案默认展开。Markdown 标题、列表、代码块、表格由 vendored `marked 12.0.2` 渲染，渲染后经 `DOMPurify 3.1.6` 消毒；链接在新窗口打开。**Tool Card** 默认折叠成一行，点击展开查看输入、结果、diff、待办与 agent 元数据；错误、人工权限决定（拒绝或 `user_*` 来源）与计划默认展开。**thinking** 折叠。工具至少覆盖 Bash、Edit/Write（统一 diff）、Read/Grep/Glob、Agent、TodoWrite、ExitPlanMode。折叠状态在 5 秒刷新后保留；加载更早页后暂停自动刷新。
- **分页**：进入会话先取最新 100 条；有更早内容时顶部显示“加载更早”，用响应里的 `before` 字节偏移继续取，插入时保持滚动位置。
- **Prompt Box**：固定在 Timeline 底部安全区之上。Enter 发送、Shift+Enter 换行；内容经 `POST /api/sessions/{id}/input` 写入 **Attach PTY**，因此 `/ship`、`/steward` 等 **Interactive Command** 仍然可用。发送后短暂轮询 Transcript 刷新 Timeline。
- **Terminal pane**：默认收起；顶栏终端按钮展开（手机全屏覆盖）。xterm.js 通过 `web/vendor/` 里的 adapter 封装，暴露 `feed` / `resize` / `input` / `theme` / `search`；搜索用 `@xterm/addon-search 0.15.0`，尺寸用 `@xterm/addon-fit 0.10.0`。终端尺寸仍只由 **Attach PTY** 决定（§18）。
- 新建会话：侧栏「＋ 新建会话」展开表单，**Working Directory** 从 `GET /api/roots` 的候选生成快捷芯片，另有 datalist 候选与已用 cwd，直接输入绝对路径也可。
- 顶栏：会话名、**Working Directory**、状态；返回总览、终端开关、会话菜单（重命名/重启/新对话/关闭）、齿轮菜单（外观；更新；关于：claude 版本）。连接状态在侧栏底部。
- 外观设置：主题（深/浅）、终端字体族（系统/JetBrains/Cascadia/Noto）、终端字号 12–28、光标闪烁。设置存在浏览器 `localStorage`，只改变本浏览器的绘制，不改变 **Terminal Size**。
- 手机：Timeline 单列；Prompt Box 固定在底部并避开安全区；抽屉可切换会话。终端底部 **Key Bar** 发送 Escape、Tab、Shift+Tab、Enter、四个方向键以及 Ctrl-C/D/L/R/U/A/E；`Ctrl` 可锁定一次。
- **Replay** 与重连：Timeline 不依赖终端；打开终端时才创建 xterm.js。收到 `scrollback` 时重置并写入，收到 `output` 时缓冲写入。终端连接断开后以指数退避重连（1、2、4……上限 30 秒），成功后走回放路径；返回总览主动断开。

第三方资产固定在 `web/vendor/`：`@xterm/xterm 5.5.0`、`@xterm/addon-fit 0.10.0`、`@xterm/addon-search 0.15.0`、`marked 12.0.2`、`DOMPurify 3.1.6`，每个目录带 `VERSION`。全部内嵌在二进制里，不增加 Node 构建步骤。

## 11. 鉴权与安全

- 单一 token，常量时间比较，HttpOnly cookie，30 天过期，`SameSite=Strict`。
- MVP 不做 TLS；Tailscale 加密传输并控制谁能到达主机。
- 服务以用户身份运行，所以访问即等于 shell 访问。token 是 Tailscale 之外的唯一边界。
- **Working Directory** 校验为已存在的目录；允许的 roots 只是 UI 便利，不是沙箱。
- `tmux` socket、配置、状态和 FIFO 权限均为 0600。
- 更新以同一用户身份执行 `claude update`，带超时并捕获输出。

## 12. 端口与启动

监听 `0.0.0.0:<port>`（配置或 `--port`）。遇到 `EADDRINUSE` 时：

- 打印端口和失败信息；
- 打印平台检查命令：Linux 用 `ss -ltnp 'sport = :<port>'`，Windows 用 `Get-NetTCPConnection -LocalPort <port>`；
- 说明 WSL 镜像网络的注意事项：Windows 可能报告端口被占用而 WSL 显示空闲；换端口或清除 Windows 侧的保留；
- 以非零状态退出。绝不自动递增端口。

## 13. 服务运维

- systemd user unit，`Restart=on-failure`，`WantedBy=default.target`，`KillMode=process`：服务停止时只结束主进程，留在服务 cgroup 里的 tmux server 继续运行（systemd 启动时把它记为 left-over process），重启后经启动对账接入（§6）。
- `loginctl enable-linger sakura`，使服务无需交互式登录即可启动。
- 优雅关闭：停止接受连接、关闭 WebSocket、解除 **Attach PTY**，保留 tmux 会话运行。
- 结构化日志写到 stderr（systemd journal）：session id、tmux 名、状态迁移、错误。

## 14. 失败模式

| 失败 | 行为 |
| --- | --- |
| 浏览器关闭 | **Attach** 关闭；tmux 与 **Session** 保留；下次 **Attach** 获得 **Replay**。 |
| 服务崩溃 | tmux 存活；启动时重连活会话并用 `capture-pane` 回填。 |
| `pipe-pane` 中断 | 读取端看到 EOF；重连一次（新 FIFO + 管道 + attach）；否则标为 `exited`。 |
| tmux server 死亡 | `has-session` 失败；其下所有 **Session** 标为 `exited`。 |
| `claude` 退出 | `pane_dead` 轮询；截图、记录退出码、状态置 `exited`。 |
| 浏览器较慢 | 丢弃该订阅者的输出分块；环形缓冲区仍保留数据。 |
| 重复创建 | Session 名唯一；冲突时加后缀。 |
| `claude` 路径错误 | 创建失败，错误中包含解析后的路径；不遗留 tmux 会话。 |

## 15. 测试

服务的 HTTP/WebSocket 边界是主 seam；**Transcript** 解析是第二个纯函数 seam，因为它拥有独立的格式契约（JSONL 事件、分支、配对、分页），用 fixture 测试比经 tmux 跑真实 `claude` 更准确。

- 测试启动真实服务，使用测试 socket 上的真实 tmux，并用桩程序代替 `claude`；通过页面使用的同一 API 驱动新建、列表、Attach、Replay、输入、调整尺寸、退出与重启。桩程序只经 `PaneCommand` 注入，生产路径始终是真实 `claude`。
- Timeline 的 HTTP 测试用 fixture Transcript 覆盖：正常消息/工具/权限、半截行、缺失文件、坏游标、分页与 Prompt Box 输入；真实 `claude` 不启动。
- `internal/transcript` 的纯单元测试用 fixture 覆盖：项目目录编码（含非 BMP 字符）、正常解析、并行工具结果配对、回滚分支、`isMeta`/`isSidechain` 噪声、缺失 Transcript、超大结果/diff 截断、按字节偏移分页。
- 其他纯单元测试：Session 命名与后缀规则、**Replay** 在转义序列边界处的裁剪、pane 命令的 shell 引号与参数形状（用 `sh -c` 实跑，假 claude 打印 argv；不启动真实 claude）。
- 测试断言边界上可观察的行为，不测内部 goroutine 结构、字段名或私有辅助函数；行为坏掉时测试必须失败。
- 任何测试都不启动真实 `claude` 或模型；真实 TUI、`/ship` 补全、页面渲染、手机键盘、Tailscale 可达性由手工验收覆盖（步骤见 `docs/OPERATIONS.md`，记录见 `docs/acceptance.md`）。
- 交付前 `go test ./...` 必须通过。

## 16. 实现切片（tickets）

具体拆票见 tracker 上的 spec #1 及其子 issue。切片顺序：单会话桩程序终端；接入真实 claude TUI；多会话列表与管理；退出与重启恢复；服务启动对账与清理；手机布局与按键栏；claude 版本与更新；开机自启与 Windows/Tailscale/手机验收。

## 17. 待定点

- 是否允许任意绝对 **Working Directory**，还是仅限配置的 roots；目前两者都允许，roots 仅作选择器默认值。
- 环形缓冲区大小：每个 **Session** 1 MiB；会话很多时再评估。
- Timeline 的显示上限（结果 32 KiB、diff 2000 行、input 64 KiB）是否合适；真实会话里再观察。
- Timeline 未加载更早页时每 5 秒重读最新一页；hooks 实时事件（后续 ticket）接入后应改为增量更新。
- 回滚后的分支、compact 边界与并行工具结果目前按父链 + `tool_use_id` 补全；真实数据里出现新形态时再调整。
- “需要你”当前用非零退出码占位，waiting-for-approval 由权限卡片 ticket 接管。

## 18. 页面外观模型

浏览器页面分三层：

- **Terminal Size** 是 tmux 与 pane 的网格大小，只由 **Attach PTY** 的尺寸决定。Terminal pane 默认收起，但终端尺寸仍只在它展开并 fit 后更新。
- 浏览器的字体大小与深/浅主题只改变 xterm.js 怎样绘制与换行，不改变 **Terminal Size**，所以手机上放大字号不会让其他 **Attach** 看到的网格跟着变化。
- 这两项设置存在浏览器 `localStorage`，按设备保留：手机用的字号不必传回桌面。Timeline 的主题跟随同一设置，但不影响终端网格。
