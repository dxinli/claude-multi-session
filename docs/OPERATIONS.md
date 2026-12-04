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

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now claude-multi-session
loginctl enable-linger "$USER"
```

`linger` 让 user unit 在开机时启动，无需交互式登录。

## Tailscale

服务监听 `0.0.0.0:<port>`。同一 tailnet 中的 Windows 浏览器或手机通过 `http://<WSL IP 或主机名>:<port>` 访问。MVP 不做 TLS；Tailscale 负责传输加密。

如果 Windows 侧报告端口被占用而 WSL 侧显示空闲，这是 WSL 镜像网络的端口保留；换一个端口或清除该保留。启动错误会打印两边的检查命令。

## Claude CLI

```sh
claude --version
claude update
```

服务启动时会解析 `claude`（优先 `config.json` 的 `claudePath`，否则 `~/.local/bin/claude`、再否则 PATH），并把结果写回配置。运行中的 **Session** 重启后才使用新版本。

## 验收真实 TUI

自动化测试用桩程序代替 `claude`；真实 TUI 按下面步骤手工验收。

1. 打开页面并登录，新建一个 **Session**，工作目录选一个项目根目录。
2. 终端出现 `Claude Code v<版本>` 头部、输入框和状态行；颜色、光标正常；窗口焦点在页面上时顶部没有 `tmux focus-events off` 警告。
3. 输入 `/shi`，补全列表应出现 `/ship` 与 `/steward (ship:steward)`。
4. 按 Escape 关闭补全列表，**不要按回车**：执行 `/ship`、`/steward` 会产生提交、推送和长时间监视等副作用。
5. 调整浏览器窗口大小，pane 尺寸跟随；刷新页面后 **Replay** 仍显示 TUI。
6. 在 TUI 里输入 `/exit` 退出 `claude`。列表应显示“已退出 · 退出码 N”，终端保留最后画面。
7. 点“重启”：TUI 回来，claude 通过 `--resume` 接着原对话。再退出，点“新对话”并确认：从空对话开始。

## 管理会话

- **新建**：点“＋ 新建会话”，工作目录可从配置 roots 的候选中选，也可直接输入任意绝对路径；会话名留空时取目录名，重名会加 `-2`、`-3` 后缀。
- **重命名**：列表项上的 ✎，名字必须在未退出的会话中唯一，重名会报错。
- **关闭**：列表项上的 ✕，确认后终止该会话的 tmux 会话并删除元数据，名字立即可复用。关闭不影响其他会话。
- **重启**：已退出的会话下方有“重启”与“新对话”。“重启”用 `--resume` 接着原对话；“新对话”换新的 Claude Session ID，从空对话开始。运行中的会话不能重启。
- 列表每 5 秒刷新一次；服务重启后列表来自 `sessions.json`。

## 日志与状态

- 日志：`journalctl --user -u claude-multi-session -f`
- 配置：`~/.config/claude-multi-session/config.json`（0600）
- 状态：`~/.local/state/claude-multi-session/sessions.json`
- tmux：`tmux -L cms ls`（私有 server；除非调试，不要在这里直接管理会话）
