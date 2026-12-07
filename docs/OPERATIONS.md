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

- 侧栏底部与齿轮菜单「关于」显示 `claude v<version>`，来自 `claude --version`，与终端里运行的结果一致；悬停可看使用的可执行文件。显示“claude 版本未知”时，悬停查看原因（例如路径不可执行）。
- 点齿轮菜单里的“更新”执行 `claude update`，按钮在服务端返回前显示“更新中…”并禁用。结束后终端上方展开结果面板：标题、状态和 CLI 的原始输出。失败时同样展开，显示错误与 CLI 已打印的内容。
- 更新成功后，侧栏底部与「关于」的版本变为新版本。**运行中的 Session 不会自动换成新版本**：它只在重启（或新建）后才使用新版本，面板里会提示受影响的会话数。
- 更新以服务用户身份执行，最长 5 分钟；同一时间只允许一个更新，另一个请求得到“已有更新正在进行”。

| 方法 | 路径 | 结果 |
| --- | --- | --- |
| GET | `/api/claude` | `{"version","path"}`；版本不可用时仍为 200，带 `error` 字段 |
| POST | `/api/claude/update` | 成功：`{"output","version"}`；失败：500，带 `output` 与 `error`；并发：409 |

## 验收真实 TUI

自动化测试用桩程序代替 `claude`；真实 TUI 按下面步骤手工验收，验收结果记录在 `docs/acceptance.md`。

1. 打开页面并登录，新建一个 **Session**，工作目录选一个项目根目录。
2. 终端出现 `Claude Code v<版本>` 头部、输入框和状态行；颜色、光标正常；窗口焦点在页面上时顶部没有 `tmux focus-events off` 警告。
3. 输入 `/shi`，补全列表应出现 `/ship` 与 `/steward (ship:steward)`。
4. 按 Escape 关闭补全列表，**不要按回车**：执行 `/ship`、`/steward` 会产生提交、推送和长时间监视等副作用。#9 因 issue 验收标准要求“手工启动 `/ship` 成功”，实际执行过一次（见 `docs/acceptance.md` §3，规则冲突已在其中记录）；其余验收仍按本条执行。
5. 调整浏览器窗口大小，pane 尺寸跟随；刷新页面后 **Replay** 仍显示 TUI。
6. 在 TUI 里输入 `/exit` 退出 `claude`。列表应显示“已退出 · 退出码 N”，终端保留最后画面。
7. 点“重启”：TUI 回来，claude 通过 `--resume` 接着原对话。再退出，点“新对话”并确认：从空对话开始。

## 手机布局与外观设置

窄屏（浏览器宽度 ≤ 720 px，例如手机竖屏）下手工验收：

1. 打开页面先看到仪表盘：会话以单列卡片呈现，点卡片进入终端；点顶栏 `←`（或按 Escape）回到仪表盘，会话仍在运行。
2. 进入终端后 ☰ 打开列表抽屉（会话卡片同款操作），点遮罩或 ✕ 收起；终端占满整个宽度，列表不再挤占屏幕。375 px 宽度下页面不应出现横向滚动条。
3. 终端下方的 **Key Bar** 发送 `Esc`、`Tab`、`⇧Tab`、`Enter`、`←`、`↑`、`↓`、`→`，以及 `Ctrl-C`、`Ctrl-D`、`Ctrl-L`、`Ctrl-R`、`Ctrl-U`、`Ctrl-A`、`Ctrl-E`。
4. 点一次 `Ctrl`（高亮），再按软键盘上的一个字母，应发送该字母的 Ctrl 组合，并自动释放；再点一次 `Ctrl` 取消。锁定的 `Ctrl` 后按方向键只发送方向键。
5. 点顶栏齿轮，点「字体」打开外观设置：切换深/浅主题、选字体族、用 −/＋ 调整字号（10–28）、开关光标闪烁。刷新页面后设置仍在（保存在本浏览器 `localStorage`）。
6. 字号只改变本浏览器的绘制与换行，不改变会话的 **Terminal Size**；另一台设备看到的网格不变。

## 管理会话

- **新建**：点“＋ 新建会话”，工作目录可从配置 roots 的候选中选，也可直接输入任意绝对路径；会话名留空时取目录名，重名会加 `-2`、`-3` 后缀。
- **重命名**：列表或卡片上的 ✎，名字必须在未退出的会话中唯一，重名会报错。
- **关闭**：列表或卡片上的 ✕，确认后终止该会话的 tmux 会话并删除元数据，名字立即可复用。关闭不影响其他会话。
- **重启**：已退出的会话在列表或卡片上有“重启”与“新对话”。“重启”用 `--resume` 接着原对话；“新对话”换新的 Claude Session ID，从空对话开始。运行中的会话不能重启。
- 列表每 5 秒刷新一次；服务重启后列表来自 `sessions.json`。

## 服务重启后会话的去向

服务停止时 tmux 会话保持运行。下次启动时对账（`docs/DESIGN.md` §6）：

- 仍在运行的会话回到列表，状态 `running`，打开即看到 `capture-pane` 回填的最后画面；
- 服务停止期间 `claude` 退出了的会话显示 `exited` 与退出码；
- tmux 会话已不存在的会话显示 `exited`；
- 名字以 `cms_` 开头、没有元数据的 tmux 会话被收养，名字取自它的 pane 当前目录；这类会话没有 **Claude Session ID**，页面只提供“新对话”重启；
- 退出超过 7 天的会话在启动时和之后每小时被清理。

对账在 tmux 无法查询时跳过并记录日志，服务照常启动。手工验收：新建会话并输入几个字，`systemctl --user restart claude-multi-session`，刷新页面后会话仍在，终端先显示重启前的画面。

## 日志与状态

- 日志：`journalctl --user -u claude-multi-session -f`
- 配置：`~/.config/claude-multi-session/config.json`（0600）
- 状态：`~/.local/state/claude-multi-session/sessions.json`
- tmux：`tmux -L cms ls`（私有 server；除非调试，不要在这里直接管理会话）
