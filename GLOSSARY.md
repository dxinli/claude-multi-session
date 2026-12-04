# claude-multi-session

一台机器上多个 **Session** 的管理器，可从浏览器经 **Tailscale** 访问；每个 Session 都是运行在 **tmux** 里的真实 Claude Code **TUI**。

## 词汇

### 会话

**Session**（会话）：
主机上的一个命名工作上下文：一个工作目录和一个专用 **tmux** 会话中运行的 **Claude 进程**。
_避免_：终端、标签页、工作区、实例

**Session Name**（会话名）：
**Session** 面向用户的标签，可编辑，在存活的 **Session** 中唯一。
_避免_：标题、slug

**Working Directory**（工作目录）：
**Session** 的 **Claude 进程**启动时所在的目录；**TUI** 在此运行，它不是沙箱边界。
_避免_：cwd、项目根、工作区

**Session State**（会话状态）：
**Session** 的生命周期位置：`running`、`attached` 或 `exited`。
_避免_：状态码、status

**Adopted Session**（收养会话）：
没有元数据的 `cms_*` tmux 会话，服务启动对账时补建元数据并接管；它没有 **Claude Session ID**，只能以“新对话”重启。
_避免_：孤儿、外来会话

**Claude Session ID**（Claude 会话 ID）：
`claude` 内部对话的标识，作为 `--session-id` 传入，`--resume` 时使用；重启后保持不变，“新对话”会换一个新值。
_避免_：会话 uuid、恢复 id

### 实时终端

**Attach**（连接）：
浏览器到 **Session** 的连接，负责把按键送入、把渲染后的终端输出送出。
_避免_：连接、加入、打开

**Attach PTY**：
主机为每个 **Session** 保留的唯一伪终端，用于接收键盘输入；所有 **Attach** 共享它。
_避免_：master、终端 fd

**Live Output**（实时输出）：
自 **Session** 启动以来 **Claude 进程**写入其 pane 的字节，通过管道捕获，而不是从 **Attach PTY** 读取。
_避免_：流、tail、日志

**Replay**（回放）：
新的 **Attach** 首先收到的内容：到此刻为止捕获的 **Live Output**，之后才是新的字节。

**Terminal Size**（终端尺寸）：
**TUI** 绘制所用的网格大小（列与行）；每个 **Session** 只有一个尺寸，由最近一次改变尺寸的 **Attach** 决定。

### 运行环境

**TUI**：
在真实终端中启动的 `claude` CLI 的交互界面；是唯一存在 **Interactive Command** 的会话类型。
_避免_：终端模式、CLI 模式

**Interactive Command**（交互式命令）：
`claude` CLI 只在 **TUI** 中提供的斜杠命令，例如 `/ship` 和 `/steward`。
_避免_：slash command、skill

**SDK Mode**：
以面向机器的流式输入输出启动的 `claude` CLI；它隐藏全部 **Interactive Command**。
_避免_：聊天模式、API 模式、headless

### 页面外观

**Appearance Settings**（外观设置）：
浏览器端保存的字体字号与深/浅主题；只影响 xterm.js 的绘制，不改变 **Terminal Size**。
_避免_：显示设置、终端配置

**Key Bar**（按键栏）：
终端下方的屏幕按键行，把 Escape、Tab、方向键与 Ctrl 组合作为终端输入发送；它是普通输入之外的补充，不替代系统键盘。
_避免_：快捷键栏、虚拟键盘

