# 领域文档

工程类 skill 在探索代码库时如何消费本仓库的领域文档。

## 探索前先读这些

- 根目录的 **`GLOSSARY.md`**。
- **`docs/adr/`**：读取与你即将改动的区域相关的 ADR。

如果这些文件不存在，**静默继续**。不要指出缺失，也不要建议预先创建。`/domain-modeling` skill（经 `/grill-with-docs` 和 `/improve-codebase-architecture` 到达）会在真正解决术语或决策时才惰性创建它们。

## 文件结构

本仓库是单上下文：

```
/
├── GLOSSARY.md
├── docs/adr/
│   ├── 0001-tmux-as-persistence-layer.md
│   └── ...
├── cmd/
├── internal/
└── web/
```

## 使用词汇表里的术语

当你的输出提到领域概念（issue 标题、重构提案、假设、测试名称），使用 `GLOSSARY.md` 定义的术语。不要漂移到词汇表明确避免的同义词。

如果你需要的概念还不在词汇表里，这是一个信号：要么你在发明项目不使用的语言（重新考虑），要么真有缺口（记下来交给 `/domain-modeling`）。

## 标出 ADR 冲突

如果你的输出与现有 ADR 矛盾，明确指出来，而不是悄悄覆盖：

> _与 ADR-0007（事件溯源订单）矛盾，但值得重新讨论，因为……_
