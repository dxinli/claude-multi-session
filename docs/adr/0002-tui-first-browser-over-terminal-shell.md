# TUI 优先：浏览器之上一层终端外壳

产品在浏览器里呈现真实 TUI；SDK Mode 聊天不是主界面。聊天时间线会成为一个无法运行用户真正需要的 Interactive Command 的会话类型的漂亮门面，所以“SDK 聊天 + PTY 逃生舱”会把日常工作赶进逃生舱，并在同一个 Working Directory 上留下两套对话。视觉投入放在外壳上：会话列表、标签页、主题、字体，以及包住 xterm.js 终端的布局。

状态：已被 ADR-0005 取代。时间线现在建立在同一个 TUI Session 之上，不是另一种 SDK Mode 会话。
