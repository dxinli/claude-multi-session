# WSL 中的 Go web 服务，浏览器客户端

会话运行在项目与 `claude` CLI 所在的 WSL 里，客户端是 Windows 与手机上的浏览器，所以“跨平台”由 Web + Go 满足，而不是桌面工具包。MVP 是一个提供内嵌页面的 Go 二进制（普通 JS 与 xterm.js，没有 TypeScript 构建链）；桌面外壳（MyGo 或 Wails）以后可以加载同一页面，不在关键路径上。

考虑过的选项：MyGo 桌面应用，终端最好（Ghostty 的模拟器），但仅限桌面，在此环境需要 WSLg 或 Windows 到 WSL 的桥接，且没有浏览器或手机访问；Wails v3 桌面应用，保留 HTML + xterm.js，但仍是仅桌面。
