# 暂停 Composer，改用 TUI 原生输入与只读图片条

**状态**：已接受。2026-12-10。部分取代 ADR-0007 关于 Composer 的决定；ADR-0007 的终端优先、Timeline 退出主界面与引擎选择不变。

ADR-0007 让 **Composer** 停靠在终端下方，作为文本与图片输入的入口。实际使用中，Composer 的焦点、裁剪五行与芯片菜单仍不够稳，用户要求先隐藏它，回到真实 TUI 自己的输入框。另一方面，xterm.js 只能渲染文本，Claude Code TUI 也不绘制图片，所以“看到插入的图片”不能靠终端模拟器本身完成。

决定：

- 暂时隐藏 Composer 表单（前端 `COMPOSER_ENABLED=false`），关闭 `composer-overlay`。TUI 自己的输入框、权限弹窗与原生选择器重新可见并获得焦点；**Key Bar** 与权限卡片保留。Composer 代码和 `/uploads` 接口保留，等后续 ticket 决定重做或删除。
- 图片改为只读展示。`GET /api/sessions/{id}/images` 从 **Transcript** 的人类 prompt 中提取 image 块，只返回 ID、mediaType、size、timestamp 与同条 prompt 的短文本；`GET /api/sessions/{id}/images/{imageID}` 按需返回解码后的原图。终端上方的可折叠 **Image Strip** 轮询列表，缩略图懒加载，点击查看原图。
- 图片来源是 TUI 实际收到的粘贴图片，不新增网页上传或路径注入。浏览器无法把图片二进制写进 TUI 的输入通道；图片条也不伪造图片内容块。
- 只展示人类 prompt 的图片；tool_result、sidechain、meta 与不可达的 rewind 分支不展示。

## 考虑过的选项

- **保留 Composer，只修交互**：用户明确要求先隐藏；继续维护一条与 TUI 输入并行的输入路径成本高。
- **网页粘贴后上传并注入路径**：需要另一个上传入口，且 xterm 仍无法显示图片；Claude 只能通过 `Read` 读取路径，体验与“插入图片”不一致。
- **在 xterm 内嵌图片（sixel / iTerm2 图像协议）**：Claude Code TUI 不输出这些序列；伪造渲染会与 TUI 自己维护的屏幕网格冲突。

## 后果

- 网页端暂时无法插入图片；只有本地 TUI 粘贴的图片能在图片条中看到。手机/Windows 上的图片输入随后续 ticket 重新设计。
- Composer 的权限/模型/上下文芯片与斜杠补全暂时不可用；这些能力仍在 TUI 原生界面中。
- 图片列表不携带 base64；图片字节按 ID 单独读取，避免一次轮询拉取数 MB JSON。图片条每 5 秒读取一次列表，`UserPromptSubmit` hook 触发一次即时刷新。
- 图片条只在有图时出现，可折叠，状态存本浏览器；终端尺寸随它出现或收起重新 fit。
