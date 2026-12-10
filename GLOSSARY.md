# claude-multi-session

一台机器上多个 **Session** 的管理器，可从浏览器经 **Tailscale** 访问；每个 Session 都是运行在 **tmux** 里的真实 Claude Code **TUI**，选中会话后主界面就是终端，**Composer** 是它下方的增强输入区。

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

**Recently Closed**（最近关闭）：
操作者显式关闭一个 **Session** 后保留 7 天的记录；tmux 已终止，记录只够以 `--resume` 恢复对话或开始新对话。
_避免_：归档、已删除、历史会话

**Activity**（活动状态）：
**Session** 当前回合的实时状态，来自 hooks：`running`、`needs_you`、`done`；只存在内存中，服务重启后清空，由下一次 hook 事件重建。它与 **Session State** 独立：`done` 的会话进程仍在 `running`。
_避免_：状态、status、阶段

**Adopted Session**（收养会话）：
没有元数据的 `cms_*` tmux 会话，服务启动对账时补建元数据并接管；它没有 **Claude Session ID**，只能以“新对话”重启。
_避免_：孤儿、外来会话

**Claude Session ID**（Claude 会话 ID）：
`claude` 内部对话的标识，作为 `--session-id` 传入，`--resume` 时使用；重启后保持不变，“新对话”会换一个新值。
_避免_：会话 uuid、恢复 id

**Managed Session**（托管会话）：
管理器创建并持有 **tmux** 与 **Attach PTY** 的 **Session**；可以输入、重启与关闭。
_避免_：自有会话、本地会话

**Shell Terminal**（纯终端）：
与 **Session** 并列的轻量实体：独立 tmux 会话 `cmst_<id>` 中运行 `$SHELL -l`，拥有 **Attach PTY**、Replay 与订阅者，但没有 hooks、**Transcript**、**Activity**、**Claude Session ID** 或 resume。元数据存在 `terminals.json`。
_避免_：SSH 终端、系统终端、终端会话

**Transcript**（会话转写）：
**claude** 为每个 **Claude Session ID** 写下的结构化事件记录（用户消息、助手回复、工具调用与结果、权限决定），存放在 `~/.claude/projects/` 下；它是 **Timeline** 的数据来源，不是终端的字节流。
_避免_：jsonl、日志、历史

**Timeline**（时间线）：
一个 **Session** 的结构化视图：实时部分来自会话事件，历史与重连来自 **Transcript**。终端优先后，页面不再渲染 Timeline；`/api/sessions/{id}/timeline` 只用于给 **Composer** 读取 `model`、`permissionMode` 与上下文用量。
_避免_：聊天记录、对话流

**Tool Card**（工具卡片）：
**Timeline** 视图模型中一次工具调用的可折叠展示单元；当前页面不渲染它。
_避免_：工具块、tool call

### 任务看板

**Task Board**（任务看板）：
未选 **Session** 时的默认总览：按 **Task Status** 分列展示 **Task**，不再是会话观察卡片。
_避免_：总览卡片、仪表盘

**Task**（任务）：
**Project** 内的一条工作项，拥有 **Task Identifier**、状态、优先级、负责人、描述与活动记录；它不是 GitHub ticket。
_避免_：issue、议题、ticket、卡片

**Task Identifier**（任务编号）：
`<PROJECT_KEY>-<n>` 形式的任务编号，由项目前缀和项目内递增序号组成。
_避免_：task id、key

**Task Status**（任务状态）：
**Task** 在看板中的位置，共七种：`backlog`（待立项）、`todo`（等待认领）、`in_progress`（处理中）、`in_review`（等你确认）、`blocked`（遇到阻碍）、`done`（完成）、`cancelled`（取消）。
_避免_：阶段、列名

**Project**（项目）：
任务看板中的独立实体：名称、**Working Directory**、README 与任务编号前缀。侧栏按 **Working Directory** 分组的“项目”不是这个实体。
_避免_：仓库、工作区、目录组

**Task Activity**（活动记录）：
**Task** 详情里的时间线条目：创建、状态/优先级/负责人变更、绑定 **Session** 与评论。
_避免_：日志、历史

**Task Version**（任务版本）：
**Task** 的乐观并发版本号；每次字段更新递增，客户端写入必须带上读取时的版本。
_避免_：revision、etag

**Linked Session**（绑定会话）：
与 **Task** 关联的一个 **Session**，用于一键聚焦或重启；**Task Status** 变化不会自动创建或切换它。
_避免_：任务会话、agent session

### 终端栈

**PTY**（伪终端）：
内核提供的一对虚拟终端设备：程序在 slave 端看到 TTY 语义（行规程、窗口大小、Ctrl-C 等信号），服务端在 master 端读写字节。它负责 I/O 与终端语义，不负责解析或绘制。
_避免_：终端、终端模拟器、管道

**Terminal Emulator**（终端模拟器）：
消费 PTY master 的输出字节，解析 VT 转义序列，维护屏幕网格并绘制；同时把键盘输入编码为字节。xterm.js、Ghostty、Windows Terminal 都属于此类。
_避免_：终端、TTY、shell

**Composer**（输入区）：
终端下方的增强输入区：格式工具、权限/模型芯片、上下文用量、图片附件、斜杠命令补全与发送按钮。它经 **Attach PTY** 把文本写进 TUI，不单独保存对话；终端仍是唯一的事实来源。它与 **Key Bar**、权限卡片同处底部 dock。**当前状态**：暂时隐藏（#70 / ADR-0008），TUI 自己的输入框重新可见；代码与接口保留，后续决定重做或删除。
_避免_：Prompt Box、聊天输入框

**Image Attachment**（图片附件）：
此前由 **Composer** 上传到 `<cwd>/.claude-multi-session/uploads/` 的图片。提示里只写绝对路径，由 TUI 识别或在需要时由 `Read` 读取；它不是内嵌图片内容块。Composer 暂停后，网页不再提供这条输入路径；上传目录自带 `.gitignore`，不会进入项目 git status。
_避免_：内嵌图片、base64 图片

**Image Strip**（图片条）：
终端上方的只读缩略图行，展示当前 **Session** 的 **Transcript** 中人类 prompt 里的图片。图片字节按 ID 单独读取，不在列表里携带 base64；不提供上传、路径注入或在 xterm 内嵌渲染。有图时出现，可折叠，折叠状态存本浏览器。
_避免_：图片附件、内嵌图片、终端图片

**Multiplexer**（复用器）：
在程序与客户端之间插入一层：为每个 pane 管理 PTY、维护自己的屏幕网格与 scrollback、支持 detach/attach。tmux 属于此类；它自带 headless 的终端模拟，但不是像素渲染器。
_避免_：tmux、会话管理器

### 控制面

**Permission Request**（权限请求）：
`claude` 在调用受保护工具前请求用户批准的交互；管理器把等待中的请求显示为网页权限卡片，可替用户允许一次或拒绝，也可交回终端处理；网页超时、页面断线或服务不可达时回落到 TUI 原生弹窗（fail-open）。
_避免_：审批、授权、permission prompt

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

