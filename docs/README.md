# BubbleEngine 产品文档

欢迎阅读 BubbleEngine（BE）文档中心。本目录提供面向人类开发者、架构师、扩展作者和 Coding Agent 的统一产品手册，并明确区分**当前内核已交付能力**与**参考实现 / 草案接口**。

返回：[English README](../README.md) · [简体中文首页](../README.zh-CN.md)

升级或接入外部工具时，先看[内核冻结与兼容契约](内核冻结与兼容契约.md)。

## 按角色导航

| 我想做什么 | 先看这里 | 延伸参考 |
| --- | --- | --- |
| 第一次动手体验 BE | [快速上手](快速上手.md)（纯 Go 双区练习 + 三段本地演练） | [示例目录总览](../examples/README.md) |
| 理解设计理念、内核分层与核心抽象 | [架构与编程模型](架构与编程模型.md) | [引擎源码导览](../engine/docs/model.md) · [Atlas 多组件样板](../plugins/atlas/) |
| 查日常命令、读回执、配合 Git 或离线交换 | [命令行与协作手册](命令行与协作手册.md) | [CLI 速查](../engine/docs/cli.md) · [契约与 Go 支持范围](../engine/docs/checks.md) · [固定根与恢复](../engine/docs/rebuild.md) |
| 诊断重跑原因、隔离调试与只读质量审阅 | [Clean 质量插件](../plugins/clean/README.md) · [重跑原因与隔离调试](../engine/docs/cli.md#隔离调试) | [引擎自组合与调试边界](../engine/docs/model.md#隔离工程的边界) |
| 开发外置工具、验证器、语言适配器或隔离后端 | [扩展协议与一致性测试](协议/README.md) | [官方一致性套件](../ci/conformance/run.py) |
| 让 Coding Agent 在围栏内安全协作 | [官方 Agent Skill](../skills/README.md) | [参与与仓库规范](../AGENTS.md) |
| 从源码复验、提交改进或反馈问题 | [仓库复验与 CI](../ci/README.md) · [参与说明](../CONTRIBUTING.md) | [项目简史、署名与名称](PROJECT.md#简体中文) |

## 文档结构说明

- **`docs/`（本目录）**：统一产品手册与四大扩展协议说明。
- **`docs/协议/`**：四大扩展协议规范（[01 视图与观测回执](协议/01-视图与观测回执协议.md)、[02 验证器与观察器](协议/02-验证器与观察器协议.md)、[03 语言适配器与入口覆盖](协议/03-语言适配器与入口覆盖协议.md)、[04 平台隔离核验接口](协议/04-平台隔离核验接口.md)）。协议 01 至 03 固定 v1 公共语义，协议 04 仍是草案，目前核验委托规则。
- **`engine/docs/`**：随 `engine-0.6.bubble` 快照一同受管导出的引擎参考文档（`model.md`、`checks.md`、`cli.md`、`rebuild.md`、`first.md`）。该目录属于 BE 受管文件，不在外部直接手改，而是与本手册互补。
- **`examples/`**：统一收纳静态示例工程/配方（`examples/projects/`）与可运行演示脚本（`examples/scripts/`）。
- **`ci/`**：仓库级检查、首用回归、官方协议一致性套件与 CI 复验说明。
- **`skills/`**：面向主流 Coding Agent 的标准 Skill 与角色工作流参考（外置说明，不把任何 LLM 绑定进内核）。

## 状态诚实原则

在阅读与引用本手册时，请留意每节对状态边界的标注：

- **已交付**：已进入当前 `engine/`、`plugins/` 或默认原生导出，并由 `ci/check.py` 与 `ci/conformance/run.py` 校验。
- **参考实验 / 草案**：已在限定样例或独立测试中验证（例如 Python `south.Rate` 跨语言实验、规则级委托一致性矩阵），但尚未形成内核内置的通用能力或最终冻结规范。
- **路线图 / 社区开放**：见[参与说明](../CONTRIBUTING.md)和双语首页的后续计划章节。
