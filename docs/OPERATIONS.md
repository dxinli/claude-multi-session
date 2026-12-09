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

- 侧栏底部 Settings 打开的弹层显示 `claude v<version>`，来自 `claude --version`，与终端里运行的结果一致；悬停可看使用的可执行文件。显示“claude 版本未知”时，悬停查看原因（例如路径不可执行）。
- 点设置里的“更新 claude”执行 `claude update`，按钮在服务端返回前显示“更新中…”并禁用。结束后同一弹层显示状态和 CLI 的原始输出。失败时同样显示错误与 CLI 已打印的内容。
- 更新成功后，侧栏底部与设置的版本变为新版本。**运行中的 Session 不会自动换成新版本**：它只在重启（或新建）后才使用新版本，状态里会提示受影响的会话数。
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

## Timeline、Composer 与右栏

- 打开页面先看到**总览**：未选会话时按 需要你 / 运行中 / 最近结束 / 观察会话 分组。点任意条目或顶部会话标签进入工作区。
- 工作区：顶部会话标签，左侧项目/会话栏（Focus、搜索），中间聊天卡片，右侧 `changes` / `files` / `graph`，底部终端 dock。右栏与终端可以从标题栏图标收起/展开；聊天卡片与右栏之间、终端 dock 顶部的分隔条可拖拽调整尺寸（双击恢复默认），尺寸保存在本浏览器 `localStorage`。
- Timeline 从 `~/.claude/projects` 下的 **Transcript** 读取（配置项 `projectsDir`）。消息与助手答案默认展开；**Tool Card** 默认折叠成一行，点开看命令/结果/diff/待办；thinking 折叠；错误、人工权限决定与计划默认展开。
- 顶部出现「加载更早」时，点击用字节偏移继续向前翻页，滚动位置保持不变。未加载更早页时 Timeline 每 5 秒重读最新一页，已经展开的卡片不会自动收起；加载更早页后暂停自动刷新，重新选中会话恢复。
- **Composer** 固定在聊天卡片底部，只在托管会话显示：Enter 发送、Shift+Enter 换行。格式工具写入 Markdown；Ask 芯片显示最新权限模式，点击等同终端 Shift+Tab；模型芯片显示最近使用的模型，点击打开终端模型选择器；上下文芯片显示最近一次请求的输入 token，点击打开 `/context`。输入 `/` 时出现命令补全（内置 + 项目/用户命令），上下键选择、Enter/Tab 填入。文本仍然写入该会话的 **Attach PTY**，所以 `/ship`、`/steward` 等 **Interactive Command** 仍然可用。
- 标题栏终端按钮打开底部 **Terminal dock**（默认收起，手机全屏）。dock 内可搜索输出、使用屏幕按键栏。关闭终端不影响会话，Composer 仍可用。
- 右侧 `changes` / `files` / `graph` 读取该会话真实的 Working Directory：`changes` 显示分支与工作区逐文件 diff，页脚同步分支与 +/-；`files` 显示 Git 跟踪与未忽略的未跟踪文件，内容只读；`graph` 显示所有 refs 的提交图（含 merge lane）与“加载更多”。面板只读，没有提交/回滚/推送按钮；不是 Git 仓库时显示原因。工作区布局参考 `claude-code-ui`（MIT）。
- 会话刚启动、还没有第一条消息时，Timeline 显示“这个会话还没有消息”，并会继续刷新；不是错误页。
- Transcript 暂时缺失或会话是收养会话（没有 **Claude Session ID**）时，Timeline 显示“暂无时间线”与原因，不是错误页。
- 托管会话还会通过 hooks 推送实时事件：工具调用在 Transcript 写入前就出现在 Timeline，`Stop`/`SubagentStop` 后状态显示“完成”；侧栏/总览徽标与浏览器标题也会跟着更新。Transcript 每 5 秒的刷新仍是最终对账，重复项按 `tool_use_id` 与 prompt 文本去重。
- 需要审批时，Timeline 上方出现**权限卡片**：显示工具名、格式化后的输入与权限建议，按钮为「允许一次」「拒绝」「去终端处理」。卡片挂起时侧栏与标题显示“需要你”；解决后卡片消失并短暂提示结果。刷新页面或换设备登录后，选中该会话会重新读取仍挂起的卡片。
- 若 Timeline 顶部或权限货架提示“尚未接受 workspace trust”，说明该 Working Directory 还没有接受 Claude 的信任对话框；hooks 与权限卡片在信任前都不会运行。打开终端接受后，下一次事件会自动生效。服务不会写全局配置。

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
4. 打开终端查看 `/status` 或重启会话，确认 `SessionStart` 已让“等待 hooks 事件”提示消失；服务重启后 tmux 会话仍在，收到下一条事件后状态恢复（内存状态不持久）。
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

## 观察会话

管理器会扫描 `<projectsDir>`（默认 `~/.claude/projects`）下的主 Transcript，把不是自己创建的 Claude 会话列为 **Observed Session**。它们只读，没有 tmux 会话与 **Attach PTY**。手工验收：

1. 在管理器之外，用普通终端进入一个项目目录运行 `claude`，产生至少一个回合的对话；先不要退出。
2. 回到页面刷新（文件监听通常立即生效，轮询兜底最多 10 秒）。总览的「观察会话」与侧栏对应目录下出现该会话，带「只读」标记。
3. 点开它：Timeline 显示观察会话的消息与 Tool Card；没有 Prompt Box、终端开关、重命名/重启/关闭，只保留「以 resume 继续」。
4. 先在原终端退出 `claude`。点「以 resume 继续」，确认框说明会新建托管会话并警告原进程可能仍在运行；`active`（文件 mtime 在 2 分钟内）时追加更高风险提示。
5. 确认后页面出现新的托管会话并自动选中，观察条目在下一次刷新时消失。在 Prompt Box 发一句话，确认 TUI 接着原对话；退出后「重启」仍能续上，「新对话」则换新的 **Claude Session ID**。
6. 如果原进程没有退出就接管，两个进程可能同时写同一 Transcript；这是用户显式确认后的选择，管理器只警告、不阻止，也不向原进程发信号。

刷新与阈值：

- `fsnotify` 监听 `projectsDir` 与各项目目录；文件事件先合并 1 秒再扫描一次，漏事件时每 10 秒轮询兜底。未变更的 Transcript 复用缓存的 cwd/标题，只做 stat，不重读。Transcript 不是实时总线。
- `active` 只看文件 mtime，阈值 2 分钟；它用于接管风险提示，不是进程存活检测。
- **Working Directory** 来自事件体里的第一个 `cwd`；不要从编码后的目录名反推。缺失 cwd 的 Transcript 仍会列出，但接管返回 400。
- 隔离实例各自有独立 `--socket` 与 `--state-dir`，但默认扫描同一个 `projectsDir`；需要互不看见观察会话时，给其中一个实例在 `config.json` 里配置不同的 `projectsDir`（例如 fixture 目录）。

## 验收真实 TUI

自动化测试用桩程序代替 `claude`；真实 TUI 按下面步骤手工验收，验收结果记录在 `docs/acceptance.md`。本节只列步骤，不代表已经执行。

1. 打开页面并登录，新建一个 **Session**，工作目录选一个项目根目录。
2. 在 Prompt Box 发送一句简单 prompt；确认它出现在 TUI 中，且一个回合后 Timeline 出现对应的用户消息、助手答案与 Tool Card。
3. 展开一个 Bash 或 Edit Tool Card，对照 TUI 的命令、结果与 diff；确认折叠/展开行为与上面描述一致。
4. 打开终端，输入 `/shi`，补全列表应出现 `/ship` 与 `/steward (ship:steward)`。按 Escape 关闭补全列表，**不要按回车**：执行 `/ship`、`/steward` 会产生提交、推送和长时间监视等副作用。
5. 调整浏览器窗口大小，终端尺寸跟随；刷新页面后终端 **Replay** 仍显示 TUI。手机布局另见下一节。
6. 在 TUI 里输入 `/exit` 退出 `claude`。总览与侧栏应显示“已退出 · 退出码 N”，Timeline 保留 Transcript 里的历史。
7. 点“重启”：TUI 回来，`claude` 通过 `--resume` 接着原对话。再退出，点“新对话”并确认：从空对话开始。
8. 触发一次权限请求，按「手工验收权限卡片」确认网页卡片、允许/拒绝、去终端处理与超时回落。

## 手机布局与外观设置

窄屏（浏览器宽度 ≤ 720 px，例如手机竖屏）下手工验收：

1. 打开页面先看到总览；四个分组（含「观察会话」）单列排列，375 px 宽度下不应出现横向滚动条。
2. 顶部 ☰ 打开侧栏抽屉（按目录分组），点遮罩或 ✕ 收起；选中会话后抽屉自动关闭。
3. 会话标签横向滚动；右侧 `changes` / `files` / `graph` 隐藏；Timeline 单列显示，Tool Card 仍是一行摘要。Composer 固定在聊天卡片底部并避开安全区，不会被键盘顶出屏幕。
4. 标题栏终端按钮打开全屏终端，底部 **Key Bar** 发送 `Esc`、`Tab`、`⇧Tab`、`Enter`、方向键与 `Ctrl-C/D/L/R/U/A/E`。点一次 `Ctrl` 高亮，下一次字符输入以 Ctrl 组合发送并自动释放；锁定后按方向键只发送方向键。
5. 点侧栏底部 Settings 打开设置：切换深/浅主题、终端字体族、字号（12–28）、光标闪烁；还能看到 claude 版本并使用“更新 claude”。刷新页面后设置仍在（保存在本浏览器 `localStorage`）。
6. 字号只改变本浏览器的终端绘制与换行，不改变会话的 **Terminal Size**；另一台设备看到的网格不变。

## 管理会话

- **新建**：点“＋ 新建会话”，工作目录可从配置 roots 的候选中选，也可直接输入任意绝对路径；会话名留空时取目录名，重名会加 `-2`、`-3` 后缀。
- **重命名**：侧栏行的 ✎、总览卡片或顶栏会话菜单；名字必须在未退出的会话中唯一，重名会报错。
- **关闭**：侧栏行的 ✕、总览卡片或顶栏会话菜单；确认后终止该会话的 tmux 会话并删除元数据，名字立即可复用。
- **重启**：总览卡片或顶栏会话菜单的“重启”与“新对话”。“重启”用 `--resume` 接着原对话；“新对话”换新的 **Claude Session ID**，从空对话开始。运行中的会话不能重启；收养会话只提供“新对话”。
- 侧栏与总览每 5 秒刷新；服务重启后列表来自 `sessions.json`。

## 服务重启后会话的去向

服务停止时 tmux 会话保持运行。下次启动时对账（`docs/DESIGN.md` §6）：

- 仍在运行的会话回到列表，状态 `running`，打开即看到 `capture-pane` 回填的最后画面；
- 服务停止期间 `claude` 退出了的会话显示 `exited` 与退出码；
- tmux 会话已不存在的会话显示 `exited`；
- 名字以 `cms_` 开头、没有元数据的 tmux 会话被收养，名字取自它的 pane 当前目录；这类会话没有 **Claude Session ID**，页面只提供“新对话”重启；
- 退出超过 7 天的会话在启动时和之后每小时被清理。

对账在 tmux 无法查询时跳过并记录日志，服务照常启动。手工验收：新建会话并输入几个字，`systemctl --user restart claude-multi-session`，刷新页面后会话仍在，终端先显示重启前的画面。

## Transcript 与前端资产

- Timeline 读取 `<projectsDir>/<encoded-cwd>/<claude-session-id>.jsonl`。`projectsDir` 默认 `~/.claude/projects`，可在 `config.json` 覆盖；手工验收时也可指向独立的 fixture 目录。
- 编码规则是 cwd 中每个非 `[A-Za-z0-9]` 的 UTF-16 code unit 变成 `-`，不可逆；不要从目录名反推 cwd。
- 网页不请求外部网络：xterm 5.5.0、addon-fit 0.10.0、addon-search 0.15.0、marked 12.0.2、DOMPurify 3.1.6 都内嵌在二进制里，版本与 sha256 记录在 `web/vendor/*/VERSION`。
- Timeline 的实时部分来自 hooks，历史与重连来自 Transcript。权限卡片由 PermissionRequest hook 驱动：网页允许/拒绝时结果直接回给 hook；去终端、超时或服务不可达时回落原生弹窗。权限历史仍以 Transcript 与终端为准。

## 日志与状态

- 日志：`journalctl --user -u claude-multi-session -f`
- 配置：`~/.config/claude-multi-session/config.json`（0600）
- 状态：`~/.local/state/claude-multi-session/sessions.json`
- per-session hooks settings：`~/.local/state/claude-multi-session/settings/<Session ID>.json`（0600）
- tmux：`tmux -L cms ls`（私有 server；除非调试，不要在这里直接管理会话）
