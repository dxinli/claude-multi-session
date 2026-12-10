# 设计：claude-multi-session

> 状态：草案。与 `REQUIREMENTS.md`、`GLOSSARY.md` 和 `docs/adr/` 配套。
> 日期：2026-12-04。

## 1. 形态

一个 Go 二进制运行在 WSL 主机上。它通过 HTTP 提供一个内嵌页面，并为每次 **Attach** 提供一个 WebSocket。

```
浏览器（xterm.js + Composer）
   │  HTTP：会话列表、Prompt Box、权限决定、新建/重命名/重启/关闭、版本/更新
   │  WS：  终端 input ↓，output/scrollback ↑；/api/events hook 事件 ↑
   ▼
Go 服务 ── tmux (-L cms) ── pane ── claude (TUI)
   │            ▲                    │
   │            │                    └── --settings <stateDir>/settings/<id>.json
   │            │                        └── hooks → 127.0.0.1/api/hooks/<id>/<token>
   │            └── pipe-pane ── FIFO ── Live Output
   ├── Attach PTY（键盘输入，输出被丢弃）
   └── Transcript（~/.claude/projects/<encoded-cwd>/<id>.jsonl）── /timeline（Composer 元数据）
```

每个 **Session** 拥有：

- 一个稳定 Session ID（UUID），用于 tmux 会话名 `cms_<id>`；
- 一个 **Claude Session ID**（UUID），作为 `--session-id` 传入，`--resume` 时使用；
- 私有 socket `cms` 上的一个 tmux 会话；
- 指向该 tmux 会话的一个 **Attach PTY**；
- 一个承载 **Live Output** 的 `pipe-pane` FIFO；
- 一个 1 MiB 的 **Live Output** 环形缓冲区，用于 **Replay**；
- 一个由 **Claude Session ID** 定位的 **Transcript**，用于 **Composer** 元数据与可选的 Timeline 视图模型；
- 一份 0600 的 per-session settings 文件（`--settings` 注入）与一个只存在状态目录里的 hook token；
- 内存中的 **Activity** 与由 hooks 推送的权限卡片状态；
- 零个或多个 **Attach** 订阅者。

浏览器的主界面是终端（ADR-0007）：**Live Output** 经 xterm.js 渲染，**Composer** 经 **Attach PTY** 写入同一个 TUI。**Timeline** 不再渲染；它的视图模型只用于给 **Composer** 读取模型、权限模式与上下文用量，数据仍来自 **Transcript** 与 hooks。

管理器只管理自己创建（或启动时收养）的 **Session**；它不扫描、也不展示外部 `claude` 进程的对话。

**Shell Terminal**（纯终端）是与 **Session** 并列的轻量实体，不是 Session 的一种：它在自己的 tmux 会话（`cmst_<id>`）里运行 `$SHELL -l`，拥有 **Attach PTY**、capture FIFO、Replay 与订阅者，但没有 hooks、**Transcript**、**Activity**、**Claude Session ID** 或 resume。元数据存在 `<stateDir>/terminals.json`，与 `sessions.json` 分开；服务重启时按 tmux 会话恢复，关闭时 kill tmux。它与 Session 复用同一套 WebSocket 帧协议。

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
internal/terminal          Manager、Shell Terminal、PTY/FIFO/Replay、terminals.json
internal/taskboard         任务看板 SQLite 存储、任务编号、版本并发、阻塞关系与活动
internal/hooks             per-session settings、hook 事件模型、workspace trust
internal/transcript        定位/解析/分页 Transcript，生成 Timeline/Composer 元数据视图模型
internal/claude            版本、更新、二进制路径解析
internal/server            HTTP 处理器、鉴权、WebSocket、hook 端点与事件广播
web/                       内嵌页面（index.html、app.js、style.css、vendor）
```

`internal/tmux` 是薄适配层：执行命令、解析输出。`internal/session` 拥有策略与状态，把 Timeline 请求转给 `internal/transcript`。`internal/transcript` 是纯读取/解析层：接受项目目录、Working Directory 与 **Claude Session ID**，不依赖 tmux 或 HTTP。`internal/hooks` 只负责 settings 形状、事件字段与 Claude 配置里的 trust 读取，不依赖 tmux。`internal/server` 拥有传输与鉴权。任何包都不导入 web 层。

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

`GET /api/events?session=<Session ID>` 是页面的实时事件流，可选 `session` 过滤；鉴权与 Origin 规则同终端 WS。它是独立于终端 **Attach** WebSocket 的、经 cookie 认证的事件流，服务端 → 客户端有三类帧：

```json
{"type":"hook","sessionId":"<Session ID>","activity":"running","event":{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"toolu_1","tool_input":{...}}}
{"type":"permission","sessionId":"<Session ID>","activity":"needs_you","card":{"id":"...","sessionId":"...","toolName":"Bash","toolInput":{...}}}
{"type":"permission_resolved","sessionId":"<Session ID>","activity":"running","cardId":"...","decision":"allow"}
```

`hook` 帧的 `event` 是 Claude Code hook 的原始字段；`activity` 是事件处理后的 **Activity**。`permission` 与 `permission_resolved` 是权限卡片挂起与解决的通知。每帧只广播给匹配的订阅者；慢客户端丢帧，页面用 5 秒轮询的会话列表、Composer 元数据与 Git 状态补齐。

## 8. HTTP API

除 `/api/login` 外，所有 `/api/` 路由都要求 cookie。唯一例外是 `POST /api/hooks/{session}/{token}`：它由 Claude Code 调用，用 URL 路径里的 per-session token 鉴权，而不是 cookie（仍只接受 loopback `RemoteAddr`，见 §11）。

| 方法 | 路径 | 请求 / 结果 |
| --- | --- | --- |
| POST | `/api/login` | `{"token":"..."}` → 设置 cookie |
| GET | `/api/sessions` | Session info 列表 |
| POST | `/api/sessions` | `{"name?","cwd","permissionMode?","model?"}` → Session；权限模式非法 400 |
| PATCH | `/api/sessions/{id}` | `{"name"}` → Session；名字为空或已被未退出的 Session 占用时 400，不存在 404 |
| POST | `/api/sessions/{id}/restart` | `{"resume":bool}`，省略按 `true` → Session；未退出 409，不存在 404 |
| DELETE | `/api/sessions/{id}` | 关闭并移除 → 204；名字立即可复用；记录进入「最近关闭」 |
| GET | `/api/closed` | 最近关闭记录（7 天），按关闭时间倒序 |
| POST | `/api/closed/{id}/reopen` | 从记录新建托管 Session → 201；有 Claude Session ID 时 `--resume`，否则新对话；不存在 404 |
| DELETE | `/api/closed/{id}` | 彻底删除记录 → 204；不存在 404 |
| GET | `/api/sessions/{id}/timeline?limit=&before=` | Timeline 视图模型；页面只取 `limit=1` 读取 Composer 元数据（模型/权限/上下文），不渲染；缺失 Transcript 仍 200；不存在 404 |
| POST | `/api/sessions/{id}/input` | `{"data":"<base64>"}` → 204；写入 Attach PTY；超过 64 KiB 413 |
| POST | `/api/sessions/{id}/uploads` | multipart `file` → 201 `{path,name,size,mime}`；图片保存到 `<cwd>/.claude-multi-session/uploads/`；仅 PNG/JPEG/GIF/WebP，最大 10 MiB；非法类型 400，超限 413，未知 Session 404 |
| GET | `/api/roots` | `{"roots":[...]}`：配置中仍然存在的目录，仅供选择，不是沙箱 |
| GET | `/api/fs?path=` | `{"path","parent?","entries":[{"name","path","isDir"}],"truncated?"}`：目录浏览器；只返回子目录，空 path 返回 roots；相对路径、非目录或不可读 400 |
| GET | `/api/claude` | `{"version","path","error?"}`；版本不可用时仍为 200，带 `error` |
| POST | `/api/claude/update` | 执行 `claude update`：成功 `{"output","version"}`，失败 500 带 `output` 与 `error`，并发 409 |
| POST | `/api/hooks/{session}/{token}` | Claude hook 回调；只接受 loopback，token 常量时间比较。普通事件 → 204；`PermissionRequest` 阻塞到网页决定或超时，200 返回 `hookSpecificOutput.decision` 或空对象；未知会话 404，token 错 401，坏 payload 400，超过 1 MiB 413 |
| GET | `/api/permissions?session={id}` | `{"cards":[...]}`：该 Session 尚待审批的权限卡片；`session` 可省略，未知会话 404 |
| POST | `/api/permissions/{cardID}` | `{"decision":"allow"\|"deny"\|"terminal"}` → 204；未知或已超时 404，已处理 409，非法 decision 400 |
| GET | `/api/events?session={id}` | hook 事件 WebSocket 升级；`session` 可省略，未知会话 404 |
| GET | `/api/ws?session={id}` | Session Attach WebSocket 升级 |
| GET | `/api/terminals` | Shell Terminal 列表，按创建时间 |
| POST | `/api/terminals` | `{"name?","cwd?}` → 201 Terminal；`cwd` 省略时用第一个 root；cwd 不可用 400 |
| DELETE | `/api/terminals/{id}` | 关闭并 kill tmux → 204；不存在 404 |
| POST | `/api/terminals/{id}/input` | 同 Session 输入端点，写入 Terminal 的 Attach PTY |
| GET | `/api/terminals/{id}/ws` | Terminal Attach WebSocket；帧协议与 `/api/ws` 相同 |
| GET | `/api/taskboard/projects` | Project 列表，含每个项目的任务数 |
| POST | `/api/taskboard/projects` | `{"name","key?","workspacePath","readme?"}` → 201 Project；Key 留空时按名称生成唯一前缀；工作目录不存在 400 |
| GET | `/api/taskboard/projects/{id}` | 单个 Project；不存在 404 |
| PATCH | `/api/taskboard/projects/{id}` | `{"name?","workspacePath?","readme?"}` → Project；项目 Key 不可改 |
| DELETE | `/api/taskboard/projects/{id}` | 删除空项目 → 204；仍有任务 409 |
| GET | `/api/taskboard/tasks?project=&q=&status=&priority=&assignee=` | Task 列表；缺省按优先级、截止日期、更新时间排序 |
| POST | `/api/taskboard/tasks` | `{"projectId","title","description?","status?","priority?","labels?","assignee?","startDate?","dueDate?","parentId?","blockedBy?","branch?"}` → 201 Task；编号在事务内递增 |
| GET | `/api/taskboard/tasks/{id}` | Task 详情，含 `blockedBy` 与按时间排序的 `activities`；不存在 404 |
| PATCH | `/api/taskboard/tasks/{id}` | 必须带 `version`；字段可选；409 `{"code":"VERSION_CONFLICT","expectedVersion","actualVersion"}`；缺 version 400 |
| DELETE | `/api/taskboard/tasks/{id}` | 删除任务及活动/阻塞边 → 204 |
| POST | `/api/taskboard/tasks/{id}/comments` | `{"body","actor?"}` → 201 Activity；更新任务 `updatedAt`，不改 `version` |
| POST | `/api/taskboard/tasks/{id}/open-session` | 聚焦存活 **Linked Session**（200 `focused`）、报告已退出（200 `exited`），或按 **Project** 的 **Working Directory** 新建并绑定（201 `created`） |

Session info：`id`、`name`、`cwd`、`permissionMode?`、`model?`（新建时选择的初始值，重启沿用）、`state`、`createdAt`、`lastOutputAt`、`exitCode?`、`cols`、`rows`、`claudeSessionId?`（用于判断关闭后能否恢复对话）、`adopted?`（`true` 表示收养会话且没有可恢复对话）、`trusted`、`activity?`（`running` / `needs_you` / `done`）、`hooksActive`。`trusted` 来自 Claude 配置里的 workspace trust；`activity` 与 `hooksActive` 只存在内存中，服务重启后从下一次事件重建。

Timeline 视图模型带 Composer 元数据：`model`、`permissionMode`、`contextTokens`（最近一次请求的 input + cache creation + cache read）、`contextWindow`（从 `api-request` 事件的 `params.betas`/`params.model` 推断：含 `context-1m` 为 1,000,000，Claude 模型默认 200,000，无法识别时为 0，页面据此只显示 token 而不编造百分比）。

任务看板的数据模型：**Project** 有 `id`、`key`（任务编号前缀）、`name`、`workspacePath`、`readme` 与 `nextNumber`；**Task** 有 `identifier`（`<key>-<n>`）、`projectId`、`title`、`description`、`status`、`priority`、`labels`、`assignee`、`startDate`、`dueDate`、`parentId`、`branch`、`sessionId`、`version` 与时间戳；**Task Activity** 有 `kind`（`created`/`status`/`priority`/`assignee`/`session`/`comment`）、`actor`、`body`、`fromValue`、`toValue`。七种 **Task Status** 为 `backlog`、`todo`、`in_progress`、`in_review`、`blocked`、`done`、`cancelled`；优先级为 `none`、`low`、`medium`、`high`、`urgent`。父任务与阻塞任务必须同项目；阻塞边和父链都拒绝形成环。

### hooks 控制面与实时事件

- 每个托管 **Session** 在 Create、Restart 与启动对账（仅活着的托管会话）时写 `<stateDir>/settings/<Session ID>.json`，Close 与过期清理时删除。目录 0700、文件 0600，写入是临时文件 + rename。
- settings 只包含 hooks：`SessionStart` 与 `PreToolUse` 用 `type:"command"` + `async:true` 的 curl（SessionStart 不支持 HTTP hook，且两者都不能阻塞 TUI）；`UserPromptSubmit`、`PostToolUse`、`PostToolUseFailure`、`Stop`、`SubagentStop`、`SessionEnd` 用 `type:"http"`，超时 5 秒（SessionEnd 1 秒）。`PermissionRequest` 也是 HTTP hook，但超时为 600 秒并带 `statusMessage:"等待网页审批…"`，因为它在网页审批期间有意阻塞 TUI。
- pane 命令为 `--session-id/--resume <ClaudeSessionID> --settings <path>`；`--bare`、`--safe-mode` 会关闭 hooks，永不使用。hook token 在 URL 路径，不在 argv；token 持久化在 `sessions.json`，服务重启后重写同一份 settings，运行中的 pane 仍然认得。
- **Claude Session ID** 会在 `/clear` 时改变：Claude Code 在同一个 pane 中换用新 ID 和新 **Transcript**，hook 端点仍是这个托管 Session。`SessionStart` 的 `source` 为 `clear` 且带回不同 ID 时，服务校验 UUID 与唯一性后更新 metadata、清空 live 项并持久化 `sessions.json`，让 Timeline、上下文芯片和之后的 `--resume` 都跟随新对话。仍在同一 transcript 记录 `/clear` 的旧版本由解析器在命令处把 `contextTokens` 清零。
- hook 端点只接受 loopback `RemoteAddr`：页面服务仍是单个监听在 `0.0.0.0` 的 listener，没有第二个 listener；它实际上只对本机可用，tailnet 调用即使拿到 token 也得到 403。
- 事件落到内存：`PreToolUse` 建/更新 running **Tool Card**（按 `tool_use_id`），`PostToolUse`/`PostToolUseFailure` 更新同一卡片；`UserPromptSubmit` 镜像 prompt；`SessionStart`/`UserPromptSubmit` 置 **Activity** 为 `running`，`Stop`/`SubagentStop`/`SessionEnd` 置 `done`。工具事件只更新卡片，不碰 **Activity**：`PreToolUse` 是异步 command hook，可能晚于结果或 Stop 到达，不能把 `ok`/`error` 或“完成”改回去。`needs_you` 由 PermissionRequest 设置，工具事件也不会清除它。
- **权限卡片**：hook 端点收到 `PermissionRequest` 时先校验 payload 的 `session_id` 等于该托管 Session 的 **Claude Session ID**（否则 400），再把卡片放进内存 registry、置 **Activity** 为 `needs_you`、通过 `/api/events` 广播 `permission` 帧，并阻塞该 HTTP hook。`PermissionRequest` 没有 `tool_use_id`，卡片 ID 取 `session_id + tool_name + tool_input` 的短哈希；同一形状的卡片同时挂起时加 `-2`、`-3` 后缀，避免互相覆盖。卡片带 `sessionId`、`claudeSessionId`、`toolName`、`toolInput`、`permissionSuggestions`、`permissionMode`、`cwd`、`createdAt`。例外：`AskUserQuestion` 由 TUI 的选项界面回答，hook 只能 allow/deny、无法代答；管理器立即返回 `{}`（无决定），不建卡片、不改 **Activity**，让提问直接出现在 TUI。
- 网页 `allow` 返回 `{"hookSpecificOutput":{"hookEventName":"PermissionRequest","decision":{"behavior":"allow"}}}`；`deny` 同形状并带 `message`。此时 TUI 不再弹原生权限窗。`terminal`（去终端处理）、超时（默认 600 秒，测试可缩短）、hook 请求被取消都返回 200 与 `{}`，即“无决定”，TUI 回落到原生弹窗（fail-open）。服务关闭时挂起卡片同样以无决定结束，避免优雅关闭等待超时。
- 卡片解决后从 registry 移除，`needs_you` 在该 Session 没有其他挂起卡片时回到 `running`，并向 `/api/events` 广播 `permission_resolved`。已解决的卡片 ID 保留一小段时间，重复决定返回 409；超时/过期的卡片返回 404。
- 失败策略 fail-open：settings 写入失败或 hook 服务不可达时 Session 照常运行，页面提示去终端处理；权限卡片在超时或服务不可达时回落到原生弹窗。per-session 严格模式（拒绝所有未在网页确认的调用）不在本期，留给后续 ticket。
- 实时项（`liveItems`）按会话保留最新 200 条，避免长会话无限增长；它们会在下一次 **Transcript** 对账后并入历史或被去重。
- `GET /api/sessions/{id}/timeline` 的最新页新增 additive 的 `liveItems`：hook 项若已有同 `tool_use_id` 的 **Transcript** 卡片，就在原卡片上更新 status/result（不重复），用户 prompt 按文本去重；其余放入 `liveItems`。更旧页保持纯 **Transcript**，分页游标语义不变。
- workspace trust：只读 `~/.claude.json`（遵守 `CLAUDE_CONFIG_DIR`）中 `projects["<abs path>"].hasTrustDialogAccepted`，先精确匹配 cwd，再向父目录查找；解析结果按配置文件路径 + mtime + size 缓存，避免每次列表刷新重复读取大文件；绝不写全局配置。未信任时 Claude 不运行 hooks，权限卡片不可用，页面提示在终端接受信任并处理权限。

### Timeline

Timeline 视图模型仍是 `/timeline` 的后端契约，但页面不再渲染 `items`；终端优先后，页面只用 `limit=1` 读取 Composer 元数据。以下字段仍按此契约维护，供 API 调用者与后续可能的抽屉使用。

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
- 实时：最新页仍可合并 hooks 的 `liveItems`，与 **Transcript** 按 `tool_use_id`/prompt 文本去重；页面不再加载 `items`，只每 5 秒读取 `limit=1` 的 Composer 元数据。权限卡片走独立的 `/api/permissions` 与事件帧，不出现在 Timeline 的 `items` 里。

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
- 状态文件 `<stateDir>/sessions.json` 保存 Session 元数据（含 per-session hook token）；写入是原子的（临时文件 + rename），权限 0600。
- 任务看板数据库 `<stateDir>/tasks.db` 使用纯 Go 的 `modernc.org/sqlite`，开启 WAL、foreign keys 与 busy timeout；任务/项目/活动/阻塞关系都在事务内写入。Session 与 Terminal 的 JSON 状态不变。
- per-session Claude settings 位于 `<stateDir>/settings/<Session ID>.json`，权限 0600；目录 0700。
- FIFO 位于 `<stateDir>/pipes/`。
- tmux 配置位于 `~/.config/claude-multi-session/tmux.conf`。

## 10. 前端

一个页面，普通 JS，无构建。工作区外壳参考 `claude-code-ui`（MIT，Copyright (c) 2026 Cuong Huu Nguyen）的布局与设计 token，按其结构重新实现：顶部会话标签、左侧项目/会话栏、主区全页终端、底部 **Composer**（ADR-0007）。

- **页面状态**：默认总览是 **Task Board**（未选 **Session** 时显示任务看板，不再有会话观察卡片）；标题栏「会话 / 任务」切换。选中 **Session** 后主区是 `session-view`：聊天头部（项目头像、名字、**Working Directory**、状态、会话菜单）、常驻终端与底部 **Composer dock**（**Key Bar**、权限货架、**Composer**）。**Shell Terminal** 不再占用主区：它在右栏 terminal 页签里以标签切换和 xterm 显示，主区的会话终端只能通过会话标签进入。不再有会话观察卡片与 **Timeline**；选中 Session 后右侧显示 **右栏**。
- **Task Board**：未选 **Session** 时的默认页面。顶部是 Project 切换（含项目设置、创建项目、项目文档）、任务搜索、优先级/负责人筛选与新建任务；下方是七列 **Task Status** 看板和统计条。卡片只显示 **Task Identifier**、标题、优先级、标签、负责人头像、评论数与 **Linked Session** 标记；描述、日期、父任务、阻塞任务与分支在右侧详情抽屉编辑。跨列拖拽立即 PATCH 并带 `version`，409 时提示并刷新；详情里的状态下拉覆盖触屏与键盘。详情含活动时间线、Markdown 评论和「在会话中打开」；项目 README 在「项目文档」里编辑/预览。手机宽度下看板横向滚动，详情抽屉与弹窗全屏。
- **侧栏**：connected 状态、工作目录分组与搜索框。桌面宽度下标题栏按钮或 `Ctrl+B` 收起/展开整个侧栏，收起状态存本浏览器；手机收进带遮罩的抽屉，按钮打开抽屉。**Session** 按 **Working Directory** 分组，组头带可旋转箭头、项目字母头像、目录名与数量；点击组头折叠/展开，状态存本浏览器。「工作目录」标题旁是一个批量折叠按钮：所有项目都收起时箭头朝右、点击全部展开，否则箭头朝下、点击全部收起；展开会同时清空每组的“只显示最近 3 个”状态。同组内按最后活动时间倒序，默认只显示最近 3 个，其余用「还有 N 个 · 显示更多」展开；搜索时忽略折叠与 3 个上限，显示全部匹配项。行保留重命名与关闭，名字旁用 `需要你`/`完成` 小徽标显示 **Activity**。侧栏底部是「最近关闭」折叠区：列出 7 天内的关闭记录，可「恢复」或「新对话」并「删除」。Shell Terminal 不再占用左栏，改列在右栏的 **terminal** 页签。登录后的首个 `/api/sessions` 响应就渲染侧栏与会话标签，不等 5 秒轮询。

- **右栏**：选中 Session 后，会话视图右侧显示 `right-panel`，含 changes / files / graph / terminal 四个页签；可拖动分隔条调整宽度（存 `cms.layout.v1`），标题栏按钮或关闭按钮收起。≤1023px 时右栏改为右侧抽屉，选择会话或终端后自动收起。changes 读取 `/git` 与 `/git/diff`，files 读取 `/files` 与 `/file`，graph 读取 `/git/log`，均为只读。terminal 页签是独立 Shell 的标签栏 + 内嵌 xterm：每个终端一个标签（`Terminal N`、运行/退出状态、关闭按钮），点击切换并重新 Attach `/api/terminals/{id}/ws`，`+ 新建` 在当前 Session 的 cwd（没有则第一个 root）创建终端并直接显示在这个区域。Session 的终端不出现在这里；terminal 页签只列出 `/api/terminals`。没有选中 Session 时，前三个页签提示选择托管会话。
- **终端**：选中会话即创建并显示 xterm.js，占主区剩余高度；切换会话时 WebSocket 重连并先用 `scrollback` 帧重置屏幕，再写入实时 `output`。**Shell Terminal** 在右栏 terminal 页签使用独立的 xterm adapter 与同一套帧协议，连接 `/api/terminals/{id}/ws`；新建终端默认使用当前 Session 的 cwd（没有则第一个 root），标签切换时重新 Attach 并回放，没有 Composer 或权限货架。xterm.js 通过 `web/vendor/` 里的 adapter 封装，暴露 `feed` / `resize` / `input` / `theme` / `search`；搜索用 `@xterm/addon-search 0.15.0`，尺寸用 `@xterm/addon-fit 0.10.0`。终端尺寸仍只由 **Attach PTY** 决定（§18）。Attach 断线后按指数退避重连；收到 `exit` 帧后停止重连并显示退出提示，重新选中会话或重启时恢复。手机宽度下底部显示 **Key Bar**（Escape、Tab、Shift+Tab、Enter、方向键、Ctrl-C/D/L/R/U/A/E）。终端获得焦点时，`Ctrl+Shift+C`、`Cmd+C` 与有选区时的 `Ctrl+C` 复制 xterm 选区（无选区的 `Ctrl+C` 仍是中断）；右键选区弹出「复制选中」。标签栏的复制按钮把选中文本写入剪贴板；没有选中时复制当前可见屏幕（排除被裁掉的底部行）。`navigator.clipboard` 不可用（HTTP 非安全上下文）时用 `document.execCommand('copy')` 兜底。**Ctrl+Enter / Cmd+Enter 在 Session 终端里发送 Ctrl+J**（Claude Code TUI 的换行键）：浏览器的 Enter 字节会被 TUI 当成提交，不能直接转发。选中 **Session** 时默认进入 `composer-overlay`：终端网格比可见 pane 多出五行（`--term-clip` 按实测行高计算），底部这几行被 `overflow: hidden` 裁掉，正好藏住 TUI 自己的输入框与状态行，而不会盖住正文；终端尺寸仍按完整网格上报。标签栏的「显示输入区」开关关闭该模式，恢复普通 fit 让 TUI 输入框与原生对话框（AskUserQuestion、权限弹窗）可见，偏好存本浏览器。
- **Composer**：停靠在终端下方，与输出区分开。格式工具写入 Markdown（粗体/斜体/行内代码/链接/列表）。图片通过选择文件、粘贴或拖入上传到 `<cwd>/.claude-multi-session/uploads/`，composer 显示缩略图；发送时把绝对路径写成 `[图片附件]` 段落。上传目录自带 `.gitignore`（`*`），不会污染项目 git status。多行文本（包括附件段落）用 bracketed paste（`ESC[200~` … `ESC[201~`）一次写入，再发送 Enter，避免逐行提交。权限芯片显示最新 `permissionMode`，点击打开 Ask before edits / Edit automatically / Plan mode / Auto mode 菜单（运行时只列 Shift+Tab 能到达的模式；`dontAsk` 只在新建会话时选择）；选择后向 **Attach PTY** 发送 Shift+Tab，并逐次重读 `/timeline?limit=1` 的 `permissionMode` 校验，最多 6 次，失败时提示到终端切换。模型芯片显示最近一次助手消息的模型，点击向终端发送 `/model` 打开 Claude Code 原生选择器（列表随当前环境变化），并把键盘焦点交给终端直到 Enter/Escape 结束。上下文芯片显示 `contextTokens / contextWindow` 的百分比与一小段环形进度（60%/85% 变色），上限未知时只显示 token；清空后显示 `0 · 0%`。点击仍发送 `/context`。输入 `/` 时弹出斜杠命令补全（内置命令 + 项目/用户 `.claude/commands` + `.claude/skills`），上下键选择、Enter/Tab 填入；命令仍经 `POST /api/sessions/{id}/input` 写入 **Attach PTY**，因此 `/ship`、`/steward` 等 **Interactive Command** 保持 TUI 行为。Enter 发送、Shift+Enter 或 Ctrl+Enter 换行；发送后短暂重读 `/timeline?limit=1` 与 `/git`，更新芯片和底部状态。**Composer** 与 **Key Bar**、权限卡片同处 `composer-dock`；选中 **Session** 且处于 `composer-overlay` 时焦点在 **Composer**，避免按键落进被裁掉的 TUI 输入框。焦点不在终端时按 Escape 会向 **Attach PTY** 发送 ESC，用于中断 TUI 当前任务，而不是退出会话视图；弹层或补全打开时 Escape 仍只关闭它们。↑/↓ 在当前视图的已发送历史里回退/前进（仅在输入为空或正在浏览历史且无选区时），发送后保持焦点。
- **权限卡片**：权限货架与 **Composer** 同处底部 dock，卡片使用与 Composer 相同的中性边框与背景，不再用强调色包整块。它来自 `/api/events` 的实时帧，选中会话时还会用 `GET /api/permissions?session=` 恢复挂起卡片，因此刷新或断线重连不丢。卡片显示 `toolName`、安全格式化（`textContent`）的 `toolInput`、可折叠的 `permissionSuggestions` 与 `permissionMode`，动作只有「允许一次」「拒绝」「去终端处理」。解决后卡片移除并显示 4 秒结果提示；提示期间货架保持可见，即使最后一张卡片已消失。选择「去终端处理」后先恢复输入区并聚焦终端，让原生权限弹窗可见。同一会话有多张卡片时逐张处理，全部结束后才离开 `needs_you`。手机宽度下动作按钮换行、货架限高滚动。
- **状态提示**：**Activity** 驱动侧栏徽标与 `document.title`（有 `needs_you` 时显示数量，当前会话 `done` 时显示完成）。权限货架在 workspace 未信任时提示“权限卡片与 hooks 实时事件暂不可用，请打开终端接受信任并处理权限弹窗”。
- **实时事件**：登录后建立全局 `/api/events` 连接；`permission` 帧插入权限卡片并把 **Activity** 置为 `needs_you`，`permission_resolved` 帧移除卡片并更新 **Activity**。`hook` 帧更新 **Activity** 与权限模式；Timeline 不再渲染，因此不再维护 live 项。5 秒轮询读取会话列表、`/timeline?limit=1` 与 `/git`，保持侧栏状态、Composer 元数据与右栏 changes 最新；files 与 graph 在页签打开或刷新时按需读取。
- 新建会话：标题栏 `+` 或空状态按钮打开弹窗。弹窗包含会话名、工作目录浏览器、权限模式与模型。目录浏览器参考 `claude-code-ui` 的 `OpenProjectDialog`：路径输入的最后一段过滤当前目录的子目录，点击目录进入下一层；输入完整路径并精确匹配某一项时直接选中它；roots 与已用 cwd 作为快捷入口。权限模式为 `manual` / `acceptEdits` / `plan` / `auto` / `dontAsk`，模型为 Default / fable / opus / sonnet / haiku / 自定义。创建时把 `permissionMode` 与 `model` 传给后端，写成 `--permission-mode` / `--model` 并存入 metadata，重启沿用；创建成功后选中新会话。
- **标题栏**：左侧「会话 / 任务」切换；会话视图显示会话标签（每页一个托管会话）与 `+`，任务视图隐藏标签与 `+`。右侧「右栏开关」「新建终端」与主题切换（设置入口在侧栏）。聊天头部显示当前会话的项目头像、名字、**Working Directory**、状态与会话菜单。连接状态在侧栏顶部。
- **设置**：侧栏底部 Settings 打开一个弹层，包含外观（主题、终端字体族、字号 12–28、光标闪烁）、claude 版本与“更新 claude”按钮及其输出。版本号只在设置弹层显示，侧栏底部不再重复。外观设置存在浏览器 `localStorage`，只改变本浏览器的绘制，不改变 **Terminal Size**。
- 手机：侧栏与右栏都为抽屉；终端占满剩余宽度，**Composer** 固定在底部并避开安全区，不被软键盘顶出屏幕；终端底部 **Key Bar** 可发送常用按键。
- **Replay** 与重连：页面不依赖 Timeline；选中会话时创建 xterm.js。收到 `scrollback` 时重置并写入，收到 `output` 时缓冲写入。终端连接断开后以指数退避重连（1、2、4……上限 30 秒），成功后走回放路径；回到空状态时主动断开。

第三方资产固定在 `web/vendor/`：`@xterm/xterm 5.5.0`、`@xterm/addon-fit 0.10.0`、`@xterm/addon-search 0.15.0`、`marked 12.0.2`、`DOMPurify 3.1.6`，每个目录带 `VERSION`。全部内嵌在二进制里，不增加 Node 构建步骤。

## 11. 鉴权与安全

- 单一 token，常量时间比较，HttpOnly cookie，30 天过期，`SameSite=Strict`。
- MVP 不做 TLS；Tailscale 加密传输并控制谁能到达主机。
- 服务以用户身份运行，所以访问即等于 shell 访问。token 是 Tailscale 之外的唯一边界。
- **Working Directory** 校验为已存在的目录；允许的 roots 只是 UI 便利，不是沙箱。
- `tmux` socket、配置、状态、settings 文件与 FIFO 权限均为 0600（settings 目录 0700）。
- hook 端点不走 cookie，凭 URL 路径里的 per-session token（常量时间比较）；即使 token 泄露，也只接受 loopback `RemoteAddr`，tailnet 客户端无法调用。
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
| 权限等待超时 | 600 秒后 hook 返回 `{}`，卡片移除，TUI 显示原生权限弹窗；页面收到 `permission_resolved`（`timeout`）。 |
| 权限请求时页面关闭/断线 | hook **不会**立即返回：它等待的是 hook HTTP 请求的上下文与 600 秒超时，不是页面事件 WS 的生命周期。关闭页面后请求继续等待，直到网页决定或超时，超时后返回 `{}` 并回落到原生弹窗。重新打开或另一个页面仍可从 `GET /api/permissions` 的挂起卡片继续作答。 |
| 会话结束（`SessionEnd`） | 该 Session 的挂起权限卡片全部以 `cancel` 结束，阻塞中的 hook 返回 `{}`，Activity 保持 `done`。 |
| 服务关闭（Shutdown） | 所有挂起卡片以 `cancel` 结束，hook 返回 `{}`，优雅关闭不等待 600 秒超时。 |
| hook 服务不可达 | Claude 的连接失败或超时让它直接回落原生权限弹窗；服务恢复后下一次请求重新生成卡片。 |

## 15. 测试

服务的 HTTP/WebSocket 边界是主 seam；**Transcript** 解析是第二个纯函数 seam，因为它拥有独立的格式契约（JSONL 事件、分支、配对、分页），用 fixture 测试比经 tmux 跑真实 `claude` 更准确。

- 测试启动真实服务，使用测试 socket 上的真实 tmux，并用桩程序代替 `claude`；通过页面使用的同一 API 驱动新建、列表、Attach、Replay、输入、调整尺寸、退出与重启。桩程序只经 `PaneCommand` 注入，生产路径始终是真实 `claude`。
- Timeline 的 HTTP 测试用 fixture Transcript 覆盖：正常消息/工具/权限、半截行、缺失文件、坏游标、分页与 Prompt Box 输入；真实 `claude` 不启动。
- `internal/transcript` 的纯单元测试用 fixture 覆盖：项目目录编码（含非 BMP 字符）、正常解析、并行工具结果配对、回滚分支、`isMeta`/`isSidechain` 噪声、缺失 Transcript、超大结果/diff 截断、按字节偏移分页。
- 其他纯单元测试：Session 命名与后缀规则、**Replay** 在转义序列边界处的裁剪、pane 命令的 shell 引号与参数形状（用 `sh -c` 实跑，假 claude 打印 argv；不启动真实 claude）。
- hooks 测试：settings 文件模式/URL/事件列表/超时（含 PermissionRequest 的 600 秒与 `statusMessage`）、pane 命令含 `--settings` 且不含 `--bare`/`--safe-mode`、token 不进 argv；hook 端点的 loopback 拒绝、错误 token、未知会话、非法 JSON、超大 body；事件广播与 `session` 过滤；**Activity** 迁移（含 late PreToolUse 不降级卡片/不撤销 done、未知事件不改状态）；liveItems 上限；`MergeLive` 的 tool_use_id 与 prompt 去重。fixture payload 在 `internal/hooks/testdata/`。
- 权限测试在 HTTP 边界驱动完整生命周期：fixture 形状的 PermissionRequest 阻塞、pending 列表（含重载）、allow/deny/terminal 的精确 hook 响应、可配置超时的 `{}` 回落、`AskUserQuestion` 立即 fail-open 且不建卡片、`session_id` 不匹配 400、重复卡片 ID 加后缀、决定接口的 400/404/409、`needs_you` 的设置与清除、`permission`/`permission_resolved` 事件帧。测试用桩 pane，不启动真实 `claude`。
- workspace trust 用临时 `~/.claude.json` 测试精确匹配与父目录继承、缓存随 mtime/size 失效，并断言只读不写。
- 任务看板测试：`internal/taskboard` 覆盖项目前缀生成、任务编号递增、七状态/优先级校验、`version` 冲突、父任务与阻塞关系的同项目/自指/环校验、评论与活动、项目删除约束、重启后持久化；`internal/server` 覆盖项目/任务 CRUD、409 的 `VERSION_CONFLICT` 细节、鉴权与 open-session 的创建/聚焦/已退出三种分支。前端用隔离实例 + headless Chromium 走看板创建、拖拽、详情 Markdown、评论、项目文档与手机布局。
- 测试断言边界上可观察的行为，不测内部 goroutine 结构、字段名或私有辅助函数；行为坏掉时测试必须失败。
- 任何测试都不启动真实 `claude` 或模型；真实 TUI、`/ship` 补全、页面渲染、手机键盘、Tailscale 可达性由手工验收覆盖（步骤见 `docs/OPERATIONS.md`，记录见 `docs/acceptance.md`）。
- 交付前 `go test ./...` 必须通过。

## 16. 实现切片（tickets）

具体拆票见 tracker 上的 spec #1 及其子 issue。切片顺序：单会话桩程序终端；接入真实 claude TUI；多会话列表与管理；退出与重启恢复；服务启动对账与清理；手机布局与按键栏；claude 版本与更新；开机自启与 Windows/Tailscale/手机验收。

## 17. 待定点

- 是否允许任意绝对 **Working Directory**，还是仅限配置的 roots；目前两者都允许，roots 仅作选择器默认值。
- 环形缓冲区大小：每个 **Session** 1 MiB；会话很多时再评估。
- Timeline 的显示上限（结果 32 KiB、diff 2000 行、input 64 KiB）仍适用于 API 调用者；页面只读取元数据，不再关心渲染上限。
- Composer 元数据每 5 秒重读 `limit=1`；hooks 事件即时更新 **Activity** 与权限模式，不依赖 Transcript 轮询。
- 回滚后的分支、compact 边界与并行工具结果目前按父链 + `tool_use_id` 补全；真实数据里出现新形态时再调整。
- “需要你”由 **Activity** 的 `needs_you` 驱动，PermissionRequest 在卡片挂起时设置它；非零退出码保留为 fallback。
- 权限等待目前总是 fail-open（超时/不可达回落原生弹窗）。per-session 严格模式（无网页确认就拒绝）尚未实现，留给后续 ticket；本期也不做“允许并记住规则”。
- **Activity** 与 hook 实时项（`liveItems`）不持久化：服务重启后清空，由下一次 hook 事件重建，历史仍以 **Transcript** 为准。
- **Task Board** 第一版只有看板：列表视图、甘特图、附件、`taskctl` 式 CLI、自动认领、多用户与 Git branch/worktree 自动绑定都不在本期。**Task** 不是 GitHub ticket；**Linked Session** 只由「在会话中打开」显式创建或聚焦，**Task Status** 不自动驱动 Session。

## 18. 页面外观模型

浏览器页面分三层：

- **Terminal Size** 是 tmux 与 pane 的网格大小，只由 **Attach PTY** 的尺寸决定。终端是会话的常驻主视图，容器尺寸变化（Composer 增高、权限卡片出现、侧栏收起）后重新 fit。
- 浏览器的字体大小与深/浅主题只改变 xterm.js 怎样绘制与换行，不改变 **Terminal Size**，所以手机上放大字号不会让其他 **Attach** 看到的网格跟着变化。
- 这两项设置存在浏览器 `localStorage`，按设备保留：手机用的字号不必传回桌面。Composer 与终端主题跟随同一设置，但不影响终端网格。
