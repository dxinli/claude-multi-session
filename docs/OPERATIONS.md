# 运维

## 启动

```sh
claude-multi-session            # 配置位于 ~/.config/claude-multi-session/config.json
claude-multi-session --port 4282
```

打开 `http://<主机>:4281`，输入配置文件中的 token，即可使用页面。

手工验收时让实例与日常服务完全隔离，互不看见、互不收养 **Session**：

```sh
claude-multi-session --port 4291 --socket cms_accept --state-dir /tmp/cms-accept
```

`--socket` 与 `--state-dir` 只用于调试，日常运行用默认值。验收结束后 `tmux -L cms_accept kill-server`，删除 `/tmp/cms-accept`。

## 开机自启（systemd）

`~/.config/systemd/user/claude-multi-session.service`：

```ini
[Unit]
Description=claude-multi-session
After=network.target

[Service]
ExecStart=%h/.local/bin/claude-multi-session
Restart=on-failure
RestartSec=3
# tmux 会话必须比服务活得久；默认的 control-group 会连同 tmux server 一起杀掉。
KillMode=process

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now claude-multi-session
loginctl enable-linger "$USER"
```

`linger` 让 user unit 在开机时启动，无需交互式登录。`KillMode=process` 只向服务主进程发信号，留在服务 cgroup 里的 tmux server 继续运行；`systemctl --user restart` 之后新进程启动时经对账重新接入（`docs/DESIGN.md` §6）。没有它，systemd 会把服务 cgroup 一并终止，重启后所有会话都变成 `exited`。

## Tailscale

服务监听 `0.0.0.0:<port>`。Windows 上的浏览器用 `http://127.0.0.1:<port>`；同一 tailnet 的其他设备（手机等）通过 Tailscale Serve 转发到 Windows 的 loopback（见下）。MVP 不做 TLS；Tailscale Serve 提供 HTTPS 与传输加密。

### WSL 镜像网络下的端口

`/etc/wsl.conf` 的 `[network]` 使用 WSL 镜像网络时，Windows 与 WSL 共享 loopback 与端口空间：WSL 里监听 `0.0.0.0:<port>` 后，Windows 的 `127.0.0.1:<port>` 直接可用；但其他设备不能直接连 Windows 的 tailnet IP 上的这个端口（Tailscale 接口不镜像进 WSL）。在 Windows 上用 Serve 转发：

```powershell
tailscale serve --bg http://127.0.0.1:<port>   # 生成 https://<节点>.<tailnet>.ts.net/
tailscale serve reset                          # 撤销转发
```

注意 Windows 的系统代理（常见为 `127.0.0.1:<port>`）默认不绕过 `100.64.0.0/10`，浏览器会经代理连 tailnet 地址而失败；把 tailnet 网段加入代理绕过列表，或使用直连。

如果 Windows 侧报告端口被占用而 WSL 侧显示空闲，这是 WSL 镜像网络的端口保留（或 Windows 侧进程占用）；换一个端口或清除该保留。启动错误会打印两边的检查命令。

## Claude CLI

```sh
claude --version
claude update
```

服务启动时会解析 `claude`（优先 `config.json` 的 `claudePath`，否则 `~/.local/bin/claude`、再否则 PATH），并把结果写回配置。运行中的 **Session** 重启后才使用新版本。

### 在页面里查看版本与更新

- 侧栏底部 Settings 打开的弹层显示 `claude v<version>`，来自 `claude --version`，与终端里运行的结果一致；悬停可看使用的可执行文件。显示“claude 版本未知”时，悬停查看原因（例如路径不可执行）。侧栏底部不再显示版本号。
- 点设置里的“更新 claude”执行 `claude update`，按钮在服务端返回前显示“更新中…”并禁用。结束后同一弹层显示状态和 CLI 的原始输出。失败时同样显示错误与 CLI 已打印的内容。
- 更新成功后，设置里的版本变为新版本。**运行中的 Session 不会自动换成新版本**：它只在重启（或新建）后才使用新版本，状态里会提示受影响的会话数。
- 更新以服务用户身份执行，最长 5 分钟；同一时间只允许一个更新，另一个请求得到“已有更新正在进行”。

| 方法 | 路径 | 结果 |
| --- | --- | --- |
| GET | `/api/claude` | `{"version","path"}`；版本不可用时仍为 200，带 `error` 字段 |
| POST | `/api/claude/update` | 成功：`{"output","version"}`；失败：500，带 `output` 与 `error`；并发：409 |
| GET | `/api/sessions/{id}/git` | 分支、ahead/behind、工作区逐文件状态与 +/-；非仓库返回 `available:false` + `reason` |
| GET | `/api/sessions/{id}/git/diff?path=` | 单文件统一 diff；不存在路径 400，非仓库返回 `available:false` |
| GET | `/api/sessions/{id}/git/log?limit=` | `--all --topo-order` 提交页（hash、parents、refs、作者、时间）；limit 上限 500 |
| GET | `/api/sessions/{id}/files` | Git 跟踪 + 未忽略未跟踪文件列表；超过 5000 条标记 `truncated` |
| GET | `/api/sessions/{id}/file?path=` | 工作区文件内容；二进制/超过 512 KiB 只返回元数据；路径逃逸 400 |
| GET | `/api/sessions/{id}/commands` | 斜杠命令补全：内置 + 项目/用户 `.claude/commands` + `.claude/skills` |

## 终端、Composer 与权限

- 打开页面先看到**任务看板**（未选会话时的默认总览）：可以创建项目、建任务、拖列改状态。选择左侧会话后主区直接是全页 Claude TUI，不用再点“终端”；标题栏「会话 / 任务」可随时切回看板。
- 工作区：顶部「会话 / 任务」切换与会话标签，左侧工作目录/会话栏（搜索、一个批量展开/收起按钮、最近关闭），主区终端或任务看板，右侧 **右栏**（changes / files / graph / terminal），底部 **Composer**。不再有会话观察卡片与 Timeline；终端与 Composer 之间是权限货架。右栏可拖动分隔条调整宽度，标题栏面板按钮收起；≤1023px 时右栏是右侧抽屉。terminal 页签只列独立 Shell，Session 的终端必须从会话标签进入。
- 终端常驻并自动 fit：切换会话时 WebSocket 重连，先用 `scrollback` 重置屏幕再写实时输出；终端顶部可搜索输出，手机底部有 **Key Bar**。会话退出后终端显示退出提示，可从会话菜单重启。在 TUI 终端里按 `Ctrl+Enter` / `Cmd+Enter` 会发送 `Ctrl+J`，这是 Claude Code 的换行键（浏览器事件里的 Enter 会直接提交）。
- **Composer** 固定在终端下方，只在托管会话显示：Enter 发送、Shift+Enter 或 Ctrl+Enter 换行。格式工具写入 Markdown；权限芯片显示最新权限模式，点击选择 Ask before edits / Edit automatically / Plan mode / Auto mode（运行时用 Shift+Tab 切换并校验）；模型芯片显示最近使用的模型，点击向终端发送 `/model` 打开原生选择器，列表跟随当前 Claude Code 环境，键盘焦点交给终端直到选择结束；上下文芯片显示最近一次请求的输入 token 与占比，点击打开 `/context`。焦点不在终端时按 Escape 会转发给 TUI 中断当前任务，而不是退出会话视图。输入 `/` 时出现命令补全（内置 + 项目/用户命令），上下键选择、Enter/Tab 填入。文本仍然写入该会话的 **Attach PTY**，所以 `/ship`、`/steward` 等 **Interactive Command** 仍然可用。
- 图片：点回形针选择文件，或直接粘贴/拖入 composer。只接受 PNG、JPEG、GIF、WebP，单张上限 10 MiB；上传后显示缩略图，发送时在提示末尾追加 `[图片附件]` 与绝对路径。文件保存在 `<cwd>/.claude-multi-session/uploads/`，目录自带 `.gitignore`（`*`），不会污染项目 git status；关闭会话不会自动删除这些文件。多行文本与附件段落用 bracketed paste 一次写入，不会逐行提交。
- 页脚显示 Git 分支与工作区 +/-；右栏 changes 读取 `GET /api/sessions/{id}/git` 与 `/git/diff`，files 读取 `/files` 与 `/file`，graph 读取 `/git/log`；都是只读，不提供提交、回滚或文件编辑。
- 终端里选中文本后，`Ctrl+Shift+C`、`Cmd+C` 或有选区时的 `Ctrl+C` 复制选区（无选区的 `Ctrl+C` 仍发送中断）；右键选区有「复制选中」。标签栏的复制按钮在有选区时复制选区，否则复制当前可见屏幕。
- 需要审批时，权限货架出现在终端与 **Composer** 之间：显示工具名、格式化后的输入与权限建议，按钮为「允许一次」「拒绝」「去终端处理」。卡片挂起时侧栏与标题显示“需要你”；解决后卡片消失并短暂提示结果。刷新页面或换设备登录后，选中该会话会重新读取仍挂起的卡片。选「去终端处理」会聚焦终端，让原生弹窗可见。
- 若权限货架提示“尚未接受 workspace trust”，说明该 Working Directory 还没有接受 Claude 的信任对话框；hooks 与权限卡片在信任前都不会运行。在终端接受后，下一次事件会自动生效。服务不会写全局配置。
- 侧栏底部的「最近关闭」可展开 7 天内的关闭记录，按是否有 **Claude Session ID** 提供「恢复」或「新对话」，并可「删除」。

## 任务看板

- 入口：标题栏「任务」，或未选会话时默认落在看板。看板顶部左侧是项目切换（菜单里有「项目设置」「创建项目」），右侧是搜索、优先级/负责人筛选与「+ 新建任务」。
- 首次使用：点「创建项目」，填项目名、可选的任务前缀（留空按项目名生成）和已存在的工作目录绝对路径。任务编号形如 `CMS-1`。每个项目还有一份 Markdown README，点项目名旁的文档图标编辑。
- 七种状态：待立项、等待认领、处理中、等你确认、遇到阻碍、完成、取消。跨列拖拽卡片即改状态；触屏或键盘可在详情抽屉的状态下拉里改。列内不提供手动排序，按优先级 → 截止日期 → 更新时间排。
- 新建任务：列头 `+` 会预填该列状态，或点右上角「+ 新建任务」。标题必填；描述、标签、负责人、起止日期、分支可选。描述与评论支持 Markdown（含表格），不支持 mermaid。
- 任务详情：点卡片打开右侧抽屉。可编辑状态、优先级、负责人、日期、父任务、阻塞任务、分支、标签与描述；也可以看活动时间线、写评论、删除任务。父任务与阻塞任务必须属于同一项目，且不能形成环。
- 「在会话中打开」：已有存活会话就聚焦；会话已退出会提示是否重启；没有会话就按项目工作目录新建一个托管 Session，并把 `sessionId` 记回任务。它不会自动改任务状态、不会注入提示、不会切分支。
- 并发：拖拽/保存都带任务 `version`。两个窗口同时改同一张卡时，后写入的一方收到 409，页面提示「任务已被其他窗口修改」并刷新，不会静默覆盖。
- 数据：`<stateDir>/tasks.db`（SQLite，WAL）。备份时连同 `tasks.db-wal` / `tasks.db-shm` 一起复制，或先停服务再复制；Session 与 Terminal 仍用各自的 JSON。
- 第一版不含：列表视图、甘特图、附件、`taskctl` 式 CLI、自动认领、多用户、Git branch/worktree 自动绑定。任务也不是 GitHub issue，不要和 tracker 上的 ticket 混用。

## hooks 实时事件与信任

每个托管 **Session** 启动时都带 `--settings <stateDir>/settings/<Session ID>.json`（0600），指向本机 `http://127.0.0.1:<port>/api/hooks/<Session ID>/<token>`。这份文件只增加 hooks，与用户自己的 hooks 合并；token 在文件里，不在命令行。

- `SessionStart`、`PreToolUse` 用异步 command hook（curl），不阻塞 TUI；其余事件用短超时 HTTP hook。`PermissionRequest` 例外：HTTP hook 超时 600 秒并显示 `等待网页审批…`，在网页决定前有意阻塞 TUI。
- hook 端点实际只对本机可用：服务只有页面那一个监听在 `0.0.0.0` 的 listener（没有第二个），端点按 `RemoteAddr` 只放行 loopback，并做 per-session token 常量时间比较。tailnet 客户端即使访问到端口也进不来。
- `liveItems`、**Activity**（运行中/需要你/完成）与待审批卡片只存在内存中；服务重启后清空，下一次 hook 事件重建。历史仍以 Transcript 为准。
- 权限卡片：网页「允许一次」或「拒绝」会直接回答 hook，TUI 不再弹原生权限窗；「去终端处理」与 600 秒超时都会返回“无决定”，回落到终端原生弹窗（fail-open）。当前不提供“允许并记住规则”，也没有 per-session 严格模式。
- `AskUserQuestion` 不走卡片：它的答案只能在 TUI 的选项界面给出，allow/deny 无法代答。管理器立即返回“无决定”，不建卡片，提问直接出现在 TUI；侧栏状态也不因它变成“需要你”。
- 关闭页面**不会**让挂起的 hook 立即返回：hook 等的是自己的 HTTP 请求上下文与 600 秒超时，不是页面事件连接。页面关闭后 hook 继续等待，直到某处（重新打开的页面或其他设备）作答或超时；超时后返回“无决定”并回落到原生弹窗。SessionEnd 会取消该会话的全部挂起卡片（hook 返回“无决定”），服务关闭会取消所有挂起卡片，优雅关闭不必等满 600 秒。
- 服务不可达或 settings 写入失败时 fail-open：会话照常运行，页面提示去终端处理。

### 手工验收 hooks

自动化测试只发 fixture payload，不启动真实 `claude`。真实 hooks 按下面步骤验收（建议用隔离实例）：

1. 用 `--port 4291 --socket cms_accept --state-dir /tmp/cms-accept` 启动，登录并新建一个已信任目录的 **Session**。
2. 确认 `/tmp/cms-accept/settings/<Session ID>.json` 存在且权限为 `600`，内容里的 URL 带该会话 ID 与 token；`tmux -L cms_accept display-message -t cms_<id> -p '#{pane_start_command}'` 应能看到 `--settings`。
3. 在 Prompt Box 发送 prompt。Transcript 尚未写入时，Tool Card 应已经以“运行中”出现，随后变成完成/失败；`Stop` 后侧栏与标题显示“完成”，重新发 prompt 后回到运行中。
4. 打开终端查看 `/status`，再发一条提示确认实时状态（需要你/运行中）恢复；服务重启后 tmux 会话仍在，收到下一条事件后状态恢复（内存状态不持久）。
5. 新建一个未在 `~/.claude.json` 中信任的目录的 **Session**：TUI 停在信任对话框，权限货架显示“权限卡片与 hooks 实时事件暂不可用，请在终端处理”。在终端接受后，发送 prompt 应恢复实时事件，且全局配置没有被服务改写。

验收结束后 `tmux -L cms_accept kill-server`，删除 `/tmp/cms-accept`。

### 手工验收权限卡片

自动化测试用 fixture payload 驱动 hook 端点，不启动真实 `claude`。真实权限弹窗按下面步骤手工验收（同样建议用隔离实例）：

1. 确认 settings 文件里存在 `PermissionRequest` HTTP hook：`url` 指向本机 `/api/hooks/...`，`timeout` 为 `600`，`statusMessage` 为“等待网页审批…”。
2. 新建已信任目录的 **Session**，在 Prompt Box 让 Claude 调用一个会触发审批的工具（例如 Bash 执行一条不在允许列表里的命令）。TUI spinner 应显示“等待网页审批…”，网页出现权限卡片，侧栏与标题显示“需要你”；此时 TUI 不应同时弹出原生权限窗。
3. 点「允许一次」：卡片消失并短暂提示“已在网页允许一次”，命令继续执行，TUI 不再补弹权限窗。
4. 再触发一次并点「拒绝」：卡片消失，TUI 把拒绝结果返回给模型；同样不出现原生弹窗。
5. 再触发一次并点「去终端处理」：卡片消失，终端 pane 自动打开，原生权限弹窗可见；在终端里选择后会话继续。
6. 触发权限后刷新页面或换一台设备选中该会话：挂起卡片应重新出现；只点一次决定，另一个页面通过事件帧同步移除卡片。
7. 触发权限后让卡片一直等待超过 600 秒（或临时缩短超时），hook 返回无决定，卡片移除，TUI 显示原生弹窗。
8. 触发权限后关闭页面（不点任何按钮）：hook 仍在等待，卡片继续挂起；重新打开页面选中该会话，卡片重新出现并可作答。若一直无人作答，则在 600 秒超时后回落原生弹窗。
9. 触发权限后让 Claude 退出（或在终端退出会话）触发 `SessionEnd`：挂起卡片被取消，hook 返回无决定，UI 中该会话不再显示卡片。
10. 触发权限后停止服务：挂起卡片被取消，hook 返回无决定后回落到原生弹窗；重启服务后页面不再显示该卡片。
11. 在未信任目录重复第 2 步：不会出现卡片，权限货架说明卡片不可用，接受信任并重启会话后才恢复。
12. 让 Claude 调用 `AskUserQuestion`（例如要求它在两个方案中选一个）：网页不应出现权限卡片，提问应立即出现在 TUI，等待时间不是 600 秒；在终端选择后会话继续。

## 验收真实 TUI

自动化测试用桩程序代替 `claude`；真实 TUI 按下面步骤手工验收，验收结果记录在 `docs/acceptance.md`。本节只列步骤，不代表已经执行。

1. 打开页面并登录，点标题栏 `+` 新建一个 **Session**，工作目录选一个项目根目录。
2. 选中会话后应直接看到全页 Claude TUI，不需要再点终端按钮；Composer 在终端下方，权限货架在两者之间（未信任目录时会先显示提示）。
3. 在 Composer 发送一句简单 prompt；确认它出现在 TUI 中并开始回答。页面不再显示 Timeline 或 Tool Card。在 TUI 本身按 `Ctrl+Enter`，输入框应换行而不是提交；再按 Enter 发送。
4. 在 Composer 粘贴或选择一张 PNG/JPEG 图片，确认出现缩略图；发送后 TUI 收到 `[图片附件]` 与绝对路径，Claude 能描述图片内容（若 TUI 未把路径识别为附件，它会用 `Read` 读取）。再发送一段多行文本，确认只提交一次、不会逐行触发。
5. 在终端顶部搜索输出、滚动 scrollback；手机宽度下确认底部 **Key Bar** 可发送常用按键。
6. 再新建一个会话并在两个会话之间切换：终端必须重连并回放各自的 scrollback，输出不能串流，尺寸随 Composer/权限货架变化重新 fit。
7. 输入 `/shi`，补全列表应出现 `/ship` 与 `/steward (ship:steward)`。按 Escape 关闭补全列表，**不要按回车**：执行 `/ship`、`/steward` 会产生提交、推送和长时间监视等副作用。
8. 调整浏览器窗口大小，终端尺寸跟随；刷新页面后终端 **Replay** 仍显示 TUI。
9. 在 TUI 里输入 `/exit` 退出 `claude`。侧栏显示“已退出 · 退出码 N”，终端显示退出提示。
10. 从会话菜单点“重启”：TUI 回来，`claude` 通过 `--resume` 接着原对话。再退出，点“新对话”并确认：从空对话开始。
11. 触发一次权限请求，按「手工验收权限卡片」确认网页卡片、允许/拒绝、去终端处理与超时回落。

## 手机布局与外观设置

窄屏（浏览器宽度 ≤ 720 px，例如手机竖屏）下手工验收：

1. 打开页面先看到空状态；375 px 宽度下不应出现横向滚动条。
2. 顶部 ☰ 打开侧栏抽屉（按目录分组），点遮罩或 ✕ 收起；选中会话后抽屉自动关闭。
3. 会话标签横向滚动；主区终端占满剩余宽度，Composer 固定在底部并避开安全区，不会被软键盘顶出屏幕。
4. 终端底部 **Key Bar** 发送 `Esc`、`Tab`、`⇧Tab`、`Enter`、方向键与 `Ctrl-C/D/L/R/U/A/E`。点一次 `Ctrl` 高亮，下一次字符输入以 Ctrl 组合发送并自动释放；锁定后按方向键只发送方向键。
5. 点侧栏底部 Settings 打开设置：切换深/浅主题、终端字体族、字号（12–28）、光标闪烁；还能看到 claude 版本并使用“更新 claude”。刷新页面后设置仍在（保存在本浏览器 `localStorage`）。
6. 字号只改变本浏览器的终端绘制与换行，不改变会话的 **Terminal Size**；另一台设备看到的网格不变。

## 管理会话

- **新建**：点标题栏 `+` 或空状态里的「新建会话」，工作目录可从配置 roots 的候选中选，也可直接输入任意绝对路径；会话名留空时取目录名，重名会加 `-2`、`-3` 后缀。
- **重命名**：侧栏行的 ✎ 或顶栏会话菜单；名字必须在未退出的会话中唯一，重名会报错。
- **关闭**：侧栏行的 ✕ 或顶栏会话菜单；确认后终止该会话的 tmux 会话并删除元数据，名字立即可复用。
- **重启**：顶栏会话菜单的“重启”与“新对话”。“重启”用 `--resume` 接着原对话；“新对话”换新的 **Claude Session ID**，从空对话开始。运行中的会话不能重启；收养会话只提供“新对话”。
- 侧栏每 5 秒刷新；服务重启后列表来自 `sessions.json`。

## 纯终端（Shell Terminal）

- 新建：标题栏的终端图标，或空状态里的「新建终端」。新终端默认使用当前 **Session** 的 **Working Directory**；没有选中会话时使用配置 roots 的第一个目录。
- 右栏 **terminal** 页签是终端标签栏 + 内嵌 xterm：每个独立 Shell 一个标签（`Terminal N`、运行/退出状态、关闭按钮），点击切换并重新 Attach `/api/terminals/{id}/ws`；`+ 新建` 创建终端后直接显示在这个区域，不再跳到主区。Session 的终端不出现在这里，只能从会话标签进入。
- 终端在独立的 tmux 会话 `cmst_<id>` 中运行 `$SHELL -l`，元数据存在 `<stateDir>/terminals.json`。服务重启后仍按 tmux 会话恢复；刷新页面会重连并回放 scrollback。
- 与 Claude **Session** 完全隔离：不产生 hooks、不写 `sessions.json`、不出现在权限卡片或会话标签里；反之 Session 也不出现在 terminal 标签栏。
- 手工验收：在右栏 terminal 页签新建终端，`cd` 到其他目录、运行 `ls` 与 `vim` 等全屏程序；再建一个终端确认出现第二个标签，来回切换确认输出不串流、主区的 Session 终端不被替换；调整窗口与侧栏，确认 xterm 重新 fit；刷新页面确认回放；重启服务确认终端仍在；关闭标签确认 tmux 会话消失。

## 服务重启后会话的去向

服务停止时 tmux 会话保持运行。下次启动时对账（`docs/DESIGN.md` §6）：

- 仍在运行的会话回到列表，状态 `running`，打开即看到 `capture-pane` 回填的最后画面；
- 服务停止期间 `claude` 退出了的会话显示 `exited` 与退出码；
- tmux 会话已不存在的会话显示 `exited`；
- 名字以 `cms_` 开头、没有元数据的 tmux 会话被收养，名字取自它的 pane 当前目录；这类会话没有 **Claude Session ID**，页面只提供“新对话”重启；
- 退出超过 7 天的会话在启动时和之后每小时被清理。

对账在 tmux 无法查询时跳过并记录日志，服务照常启动。手工验收：新建会话并输入几个字，`systemctl --user restart claude-multi-session`，刷新页面后会话仍在，终端先显示重启前的画面。

## Transcript 与前端资产

- `/timeline` 读取 `<projectsDir>/<encoded-cwd>/<claude-session-id>.jsonl`。`projectsDir` 默认 `~/.claude/projects`，可在 `config.json` 覆盖；手工验收时也可指向独立的 fixture 目录。页面只用它读取 Composer 元数据。
- 编码规则是 cwd 中每个非 `[A-Za-z0-9]` 的 UTF-16 code unit 变成 `-`，不可逆；不要从目录名反推 cwd。
- 网页不请求外部网络：xterm 5.5.0、addon-fit 0.10.0、addon-search 0.15.0、marked 12.0.2、DOMPurify 3.1.6 都内嵌在二进制里，版本与 sha256 记录在 `web/vendor/*/VERSION`。
- 权限卡片由 PermissionRequest hook 驱动：网页允许/拒绝时结果直接回给 hook；去终端、超时或服务不可达时回落原生弹窗。权限历史仍以 Transcript 与终端为准；页面不再渲染 Timeline。

## 日志与状态

- 日志：`journalctl --user -u claude-multi-session -f`
- 配置：`~/.config/claude-multi-session/config.json`（0600）
- 状态：`~/.local/state/claude-multi-session/sessions.json`
- 任务看板：`~/.local/state/claude-multi-session/tasks.db`（SQLite，WAL；同目录的 `-wal`/`-shm` 是运行期文件）
- per-session hooks settings：`~/.local/state/claude-multi-session/settings/<Session ID>.json`（0600）
- tmux：`tmux -L cms ls`（私有 server；除非调试，不要在这里直接管理会话）
