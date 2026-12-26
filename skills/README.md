# BubbleEngine 官方 Coding Agent Skill 仓库

本目录提供面向主流 Coding Agent（Claude Code、Codex、Cursor、Antigravity 及通用 CLI Agent）的标准 Skill 与角色工作流参考。

> **架构边界**：BE 内核绝不内置 LLM 调度器或 Agent 编排框架。所有 Agent 引导、角色分工与防误操作规范均以外置 Markdown Skill 形式维护，任何 Agent 都必须通过正常的 `be` CLI 校验、权限检查与人工/独立复核流程，不具备绕过能力。

返回：[产品文档导航](../docs/README.md) · [仓库协作规范](../AGENTS.md)

## 目录结构

```text
skills/
├── README.md
└── bubbleengine/
    ├── SKILL.md                          # 核心入口（触发边界、标准循环、诚实读回执、硬护栏）
    └── references/
        ├── architect-workflow.md         # 架构师 / 维护者工作流（契约、提案、Atlas、Git 同步）
        ├── developer-workflow.md         # 受限开发者工作流（--draft、--quick、拒绝排查）
        └── protocols-cheatsheet.md       # 退出码、JSON 信封、observations 与四大协议速查
```

## 接入方式

将 `skills/bubbleengine/` 复制或符号链接到对应 Agent 的技能目录即可（示例以仓外使用为准）：

| Agent / 工具 | 推荐位置 |
| --- | --- |
| Claude Code | `~/.claude/skills/bubbleengine/` 或项目 `.claude/skills/bubbleengine/` |
| Codex CLI | `~/.agents/skills/bubbleengine/` 或项目 `.agents/skills/bubbleengine/` |
| Antigravity | `~/.agents/skills/bubbleengine/` 或工作区技能目录 |
| Cursor / 通用 CLI Agent | 在系统提示或规则文件中引用 `skills/bubbleengine/SKILL.md` |

安装时请保留 `references/` 子目录与相对路径不变，便于 Agent 按需读取对应角色参考。
