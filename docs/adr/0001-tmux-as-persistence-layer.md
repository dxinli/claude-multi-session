# tmux 作为持久层，而不是渲染层

会话必须在浏览器标签关闭、Web 服务崩溃和服务重启后存活，而唯一保留 `/ship` 和 `/steward` 的会话类型是真实 TUI。我们让每个 Session 成为私有 tmux socket 上的独立 tmux 会话，并且不把“浏览器直接附着 tmux”作为渲染路径：主机为每个 Session 保留一个 Attach PTY，键盘输入经它送到 tmux，输出则被读取并丢弃。Live Output 改用 `tmux pipe-pane` 把 pane 的原始字节写入 FIFO 捕获，因此 Web 侧不依赖 tmux 向客户端发送的屏幕差分。

考虑过的选项：不经过 tmux 直接 fork PTY（服务一死所有会话丢失，最终仍需要一个 supervisor）；每个浏览器连接一个 `tmux attach`（不同尺寸的窗口会争抢 pane，客户端收到有损的屏幕差分）；把 SDK Mode 作为主会话（没有 Interactive Command）。
