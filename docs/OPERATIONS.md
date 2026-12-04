# 运维

## 启动

```sh
claude-multi-session            # 配置位于 ~/.config/claude-multi-session/config.json
claude-multi-session --port 4282
```

打开 `http://<主机>:4281`，输入配置文件中的 token，即可使用页面。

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

运行中的 **Session** 重启后才使用新版本。

## 日志与状态

- 日志：`journalctl --user -u claude-multi-session -f`
- 配置：`~/.config/claude-multi-session/config.json`（0600）
- 状态：`~/.local/state/claude-multi-session/sessions.json`
- tmux：`tmux -L cms ls`（私有 server；除非调试，不要在这里直接管理会话）
