# 验收记录

本文件记录在本机真实环境中的手工验收。每条记录只写实际执行过的命令与观察到的结果；未执行或未通过的项如实标注。

## Ticket #9：开机自启与 Windows/Tailscale/手机验收（2026-12-05）

环境：

- WSL2（Ubuntu 24.04，`/etc/wsl.conf` 开启 `systemd=true`），镜像网络：WSL 与 Windows 共享 `192.168.2.100`，Windows 的 `127.0.0.1` 可直接访问 WSL 监听端口。
- Windows 11；Tailscale 已登录，节点 `sakura` = `100.114.51.121` / `sakura.tailae9a40.ts.net`；Windows 配置了系统代理 `127.0.0.1:7890`。
- 服务：`~/.local/bin/claude-multi-session`（`feat/9-autostart-acceptance`，基线 `987d799`；第 1–5 项直接验收日常服务，没有另开隔离实例：当时没有并行验收在跑），配置 `~/.config/claude-multi-session/config.json`，端口 4297，状态目录 `~/.local/state/claude-multi-session`，tmux socket `cms`。
- `claude` 2.1.337（`/home/sakura/.local/bin/claude`）。

### 1. systemd user unit 与 linger

```sh
cat ~/.config/systemd/user/claude-multi-session.service
systemctl --user daemon-reload
systemctl --user enable --now claude-multi-session
loginctl enable-linger sakura
systemctl --user status claude-multi-session --no-pager
loginctl show-user sakura -p Linger
```

观察：unit 已 `enabled`、`active (running)`；`Linger=yes`；journal 显示 `服务已启动 addr=[::]:4297`。

第一次 `systemctl --user restart` 时发现：会话在重启后全部变成 `exited`。服务以普通 `exec.Command` 启动 tmux，没有另建 scope，tmux server 就落在服务的 cgroup 里；journal 的 `claude-multi-session.service: Consumed ...` 说明默认的 `KillMode=control-group` 停止服务时把该 cgroup（含 tmux server）一并终止了。unit 增加：

```ini
KillMode=process
```

之后 `systemctl --user restart` 会话保持 `running`，页面重新 Attach 后 Replay 仍是重启前的画面（见第 5 项）。

**主机重启后的可用性：未执行。** 在本会话内重启 WSL 会结束当前会话；用户选择稍后自行重启并验证：重启后确认 `systemctl --user is-active claude-multi-session` 为 `active`（unit 已 enable 且 linger 已开），页面可打开。

### 2. Windows 浏览器经 Tailscale Serve 创建 Session

WSL 镜像网络不会把 WSL 的监听端口暴露到 Windows 的 Tailscale 接口。访问路径是 Windows 浏览器 → Windows 自己的 Tailscale Serve（tailnet 上的 `https://`）→ Windows loopback → WSL 的 4297，因此在 Windows 上转发：

```powershell
tailscale serve --bg http://127.0.0.1:4297
```

`tailscale serve status` 输出 `https://sakura.tailae9a40.ts.net/` → `proxy http://127.0.0.1:4297`。Windows 上 `curl https://sakura.tailae9a40.ts.net/` 返回 200。

用 Windows Chrome (158.0.8127.89) 打开该地址（浏览器需绕过系统代理访问 `100.64.0.0/10`；验收时以 `--no-proxy-server` 启动）：

- 输入 token 后进入页面；`location.origin` = `https://sakura.tailae9a40.ts.net`，`window.isSecureContext` = true。
- 新建会话 `cms-t9-win`（工作目录本仓库），终端显示 `Claude Code v2.1.337` 头部，状态 `running`（之后已关闭该会话）。
- 在 TUI 输入 `/shi`，补全列表同时出现 `/ship` 与 `/steward`。

### 3. 手工启动 `/ship`

在 `cms-t9` 会话（工作目录本仓库；此前已创建、一直在运行，不是第 2 项新建的那个）里，从 Windows Chrome 打开 `https://sakura.tailae9a40.ts.net/` 并附加到该会话，输入 `/ship` 并回车。TUI 显示 `Mustering…`，随后自行 `git fetch origin main`、比较分支差异、提交并推送：

```text
/ship pushed feat/9-autostart-acceptance to dxinli/claude-multi-session and opened pull request #19 as you,
ready for review: https://github.com/dxinli/claude-multi-session/pull/19
```

`gh pr view 19` 确认 PR 为 `OPEN`、非 draft，基线 `main`。`/ship` 之后提示本会话的 `/code-review` 是项目内的同名 skill，无法在此会话内监视 PR，建议用 `/steward`；这不影响“`/ship` 启动成功”这一项。

本次 `/ship` 违反了 CLAUDE.md“验收 `/ship` 时只输入 `/shi`、不执行”的边界：issue #9 的验收标准要求“手工启动 `/ship` 成功”，两条规则冲突，这里按 issue 执行，并记下这一冲突。

### 4. 手机浏览器

- 真机（`meizu-21`，在 tailnet 中在线）：用户在该手机上用浏览器打开 `https://sakura.tailae9a40.ts.net/`，打开 `cms-t9`，能读取终端输出、输入文字并使用按键栏（Esc、Tab、方向键、Ctrl）。结果由用户操作确认，未截图存档。
- 替代检查（本机 Chromium，390×780，触摸视口）：会话可读（终端显示 Claude Code 画面）、可输入、按键栏可用，发送 Tab 与字符成功；窄屏下 ☰ 抽屉正常打开与收起。这不等于真机验收。

### 5. 页面刷新与服务重启后会话仍在

在 `cms-t9` 里输入 `/hi t9 marker` 并回车，然后：

```sh
systemctl --user restart claude-multi-session
```

观察：页面刷新后列表仍显示 `cms-t9`，状态 `运行中`；重新 Attach 后 Replay 保留重启前的 `/hi t9 marker`。`tmux -L cms list-sessions` 输出里仍有该会话（名字形如 `cms_<uuid>`）。

### 6. Windows 侧端口冲突提示

在 Windows 上用 `TcpListener` 占用 4298（WSL 内 `ss -ltn` 看不到该监听），再在 WSL 启动服务：

```sh
claude-multi-session --port 4298 --socket cms9b --state-dir /tmp/cms9b
```

观察：退出码 1，输出包含端口号、WSL 检查命令 `ss -ltnp 'sport = :4298'`、Windows 检查命令 `Get-NetTCPConnection -LocalPort 4298`、WSL 镜像网络说明与“服务不会自动递增端口”；没有监听成功。

### 7. 自动化测试

```sh
go test ./...
```

在提交验收文档之前、当时的分支 HEAD 上运行，全部通过（`internal/claude`、`internal/server`、`internal/session`、`internal/shell`、`internal/tmux`、`web`）。
