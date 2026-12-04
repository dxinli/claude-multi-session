# 每个 Session 只运行一个工具：claude

一个 Session 只运行 `claude` CLI，不运行别的。领域模型保留 tool 字段，以便以后加入其他 CLI，但现在不构建它们的抽象：启动、恢复和重启规则因 CLI 而异，而用户的 Interactive Command 是 claude 的。多 CLI 支持是同类工具（kojo）中成本最高、在这里收益最小的部分。
