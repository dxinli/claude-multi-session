# 设计：claude-multi-session

> 状态：草案。与 `REQUIREMENTS.md`、`GLOSSARY.md` 和 `docs/adr/` 配套。
> 日期：2026-12-04。

## 1. 形态

一个 Go 二进制运行在 WSL 主机上。它通过 HTTP 提供一个内嵌页面，并为每次 **Attach** 提供一个 WebSocket。

```
浏览器 (xterm.js)
   │  HTTP：会话列表、新建、重命名、重启、关闭、claude 版本/更新
   │  WS：  input ↓，output/scrollback ↑
   ▼
Go 服务 ── tmux (-L cms) ── pane ── claude (TUI)
   │            ▲
   │            └── pipe-pane ── FIFO ── Live Output
   └── Attach PTY（键盘输入，输出被丢弃）
```

每个 **Session** 拥有：

- 一个稳定 Session ID（UUID），用于 tmux 会话名 `cms_<id>`；
- 一个 **Claude Session ID**（UUID），作为 `--session-id` 传入，`--resume` 时使用；
- 私有 socket `cms` 上的一个 tmux 会话；
- 指向该 tmux 会话的一个 **Attach PTY**；
- 一个承载 **Live Output** 的 `pipe-pane` FIFO；
- 一个 1 MiB 的 **Live Output** 环形缓冲区，用于 **Replay**；
- 零个或多个 **Attach** 订阅者。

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
internal/config            配置文件、token 生成、roots
internal/tmux              socket "cms" 上的命令封装；不含策略
internal/session           Manager、Session、环形缓冲、元数据、生命周期
internal/claude            版本、更新、二进制路径解析
internal/server            HTTP 处理器、鉴权、WebSocket
web/                       内嵌页面（index.html、app.js、style.css、vendor/xterm）
```

`internal/tmux` 是薄适配层：执行命令、解析输出。`internal/session` 拥有策略与状态。`internal/server` 拥有传输与鉴权。任何包都不导入 web 层。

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
| GET | `/api/roots` | `{"roots":[...]}`：配置中仍然存在的目录，仅供选择，不是沙箱 |
| GET | `/api/claude` | `{"version","path","error?"}`；版本不可用时仍为 200，带 `error` |
| POST | `/api/claude/update` | 执行 `claude update`：成功 `{"output","version"}`，失败 500 带 `output` 与 `error`，并发 409 |
| GET | `/api/ws?session={id}` | WebSocket 升级 |

Session info：`id`、`name`、`cwd`、`state`、`createdAt`、`lastOutputAt`、`exitCode?`、`cols`、`rows`、`adopted?`（`true` 表示收养会话）。

## 9. 配置与状态

配置文件：`~/.config/claude-multi-session/config.json`，权限 0600。

```json
{
  "port": 4281,
  "token": "<首次运行时生成>",
  "roots": ["/home/sakura/code/project"],
  "claudePath": "/home/sakura/.local/bin/claude",
  "stateDir": "/home/sakura/.local/state/claude-multi-session"
}
```

- `token` 缺失时用 32 个随机字节生成。
- `claudePath` 可以为空：依次解析 `~/.local/bin/claude`、`PATH`。
- 状态文件 `<stateDir>/sessions.json` 保存 Session 元数据；写入是原子的（临时文件 + rename）。
- FIFO 位于 `<stateDir>/pipes/`。
- tmux 配置位于 `~/.config/claude-multi-session/tmux.conf`。

## 10. 前端

一个页面，普通 JS，无构建。两个视图：**仪表盘**（默认）与**终端视图**，共用顶栏与会话列表：

- **仪表盘**：**Session** 以卡片网格呈现（宽屏多列，手机单列），每张卡片显示状态点、名字、状态徽章、**Working Directory**、最后输出时间；操作：新建、重命名、关闭；`exited` 的会话另有“重启”（接着原对话）与“新对话”（丢弃原对话，先确认）。没有会话时卡片区显示引导文案。
- **终端视图**：点卡片进入，填满窗口的 xterm.js 终端；顶栏左侧出现返回按钮（`←`），按 Escape 或返回键回到仪表盘，**Session 仍在运行**。侧栏列表与仪表盘同源，5 秒轮询刷新。
- 左侧：**Session** 列表（手机收进带遮罩的抽屉，☰ 在终端视图可重新打开）的紧凑形态，与仪表盘卡片同步。
- 新建会话：侧栏「＋ 新建会话」展开表单，**Working Directory** 从 `GET /api/roots` 的候选生成快捷芯片，另有 datalist 候选与已用 cwd，直接输入绝对路径也可。
- 顶栏：会话名与目录（终端视图）、连接状态指示（侧栏底部，绿/黄/红点）、齿轮菜单（字体；更新；关于：claude 版本，同时显示在侧栏底部）。
- 手机：终端视图底部的 **Key Bar** 发送 Escape、Tab、Shift+Tab、Enter、四个方向键，以及 Ctrl-C/D/L/R/U/A/E；`Ctrl` 是可锁定的修饰键，锁定后下一次字符输入以 Ctrl 组合发送。按键栏只在窄屏或触摸设备上显示，且只在终端视图出现。
- 齿轮菜单「字体」打开外观设置：字号 10–28、字体族（系统/JetBrains/Cascadia/Noto）、主题（深/浅）、光标闪烁；窄屏是底部弹层，宽屏是顶栏下的弹层。设置存在浏览器 `localStorage`，只改变本浏览器的绘制，不改变 **Terminal Size**（§18）。
- **Replay** 处理：收到 `scrollback` 时 `term.reset()`，写入字节，滚到底部；收到 `output` 时经 requestAnimationFrame 缓冲写入。
- 重连：终端视图的关闭处理器以指数退避重试（1、2、4……上限 30 秒），成功后走回放路径；返回仪表盘即主动断开，切回会话时重连。

xterm.js 放在 `web/vendor/xterm/` 下并内嵌。具体分发形态（UMD 脚本还是 ES 模块）在实现时确定；不增加 Node 构建步骤。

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

按 spec #1 的决定，只保留**一个 seam**：服务的 HTTP/WebSocket 边界。

- 测试启动真实服务，使用测试 socket 上的真实 tmux，并用桩程序代替 `claude`；通过页面使用的同一 API 驱动新建、列表、Attach、Replay、输入、调整尺寸、退出与重启。桩程序只经 `PaneCommand` 注入，生产路径始终是真实 `claude`。
- 纯单元测试：Session 命名与后缀规则、**Replay** 在转义序列边界处的裁剪、pane 命令的 shell 引号与参数形状（用 `sh -c` 实跑，假 claude 打印 argv；不启动真实 claude）。
- 测试断言边界上可观察的行为，不测内部 goroutine 结构、字段名或私有辅助函数；行为坏掉时测试必须失败。
- 任何测试都不启动真实 `claude` 或模型；真实 TUI、`/ship` 补全、页面渲染、手机键盘、Tailscale 可达性由手工验收覆盖（步骤见 `docs/OPERATIONS.md`，记录见 `docs/acceptance.md`）。
- 交付前 `go test ./...` 必须通过。

## 16. 实现切片（tickets）

具体拆票见 tracker 上的 spec #1 及其子 issue。切片顺序：单会话桩程序终端；接入真实 claude TUI；多会话列表与管理；退出与重启恢复；服务启动对账与清理；手机布局与按键栏；claude 版本与更新；开机自启与 Windows/Tailscale/手机验收。

## 17. 待定点

- xterm.js 的发行包与版本。
- 是否允许任意绝对 **Working Directory**，还是仅限配置的 roots；目前两者都允许，roots 仅作选择器默认值。
- 环形缓冲区大小：每个 **Session** 1 MiB；会话很多时再评估。

## 18. 页面外观模型

浏览器页面分三层：

- **Terminal Size** 是 tmux 与 pane 的网格大小，只由 **Attach PTY** 的尺寸决定。
- 浏览器的字体大小与深/浅主题只改变 xterm.js 怎样绘制与换行，不改变 **Terminal Size**，所以手机上放大字号不会让其他 **Attach** 看到的网格跟着变化。
- 这两项设置存在浏览器 `localStorage`，按设备保留：手机用的字号不必传回桌面。
