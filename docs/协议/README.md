# BubbleEngine 扩展协议与一致性测试

本目录定义 BubbleEngine（BE）对外解耦的四份扩展协议。核心团队通过协议与官方一致性测试集（`ci/conformance/run.py`）锚定语义边界，不把 LLM 编排、具体语言运行时或部署沙箱硬编码进内核。

返回：[产品文档导航](../README.md) · [仓库复验与 CI](../../ci/README.md)

## 协议总览与当前状态

| 编号 | 协议名称 | 当前状态 | 一致性入口（`ci/conformance/run.py`） |
| --- | --- | --- | --- |
| 01 | [视图与观测回执协议](01-视图与观测回执协议.md) | **已交付基线（v1）** | `p1_receipt` |
| 02 | [验证器与观察器协议](02-验证器与观察器协议.md) | **已交付基线（v1）** | `p2_contracts` |
| 03 | [语言适配器与入口覆盖协议](03-语言适配器与入口覆盖协议.md) | **公共端口契约 v1**，费率与批量版本检查。语言专项分别列明 | `p3_language`，按需加 `--with-python-rates`、`--rates`、`--refusals` 或 `--batch` |
| 04 | [平台隔离核验接口](04-平台隔离核验接口.md) | **接口草案**（规则级一致性已入仓；OS 启动前隔离目前位于仓外离线 Linux 实验） | `p4_isolation`（`scope: "rule-level-conformance"`） |

详见[内核冻结与兼容契约](../内核冻结与兼容契约.md)。

## 通用版本与安全原则

1. **显式主版本**：CLI 回执使用 `schema: 1`；视图与提案文档分别使用 `version: 1`。读取视图时允许忽略新增的展示字段；重写声明、提案或组记录时遇到不支持的语义字段必须拒绝；**未知主版本必须拒绝**。
2. **空集合兼容**：JSON 数组中的 `null` 与空数组 `[]` 均视为无条目。
3. **完整引用**：文档中的 `name@…` 仅为可读示意；实际交互与确认必须传递完整的 `资产名@64位十六进制摘要`。
4. **外置工具无批准权**：BE 不搜索也不执行插件。`Atlas`、`Guard` 或任何第三方工具输出的报告、退出码、HTML 或组名都不是批准；最终准入必须由 BE 独立校验候选、权限与验证结果。
5. **诚实汇报**：缺失字段表示未知，不能报告为通过；局部验证不能报告为全范围通过；规则级一致性不能冒充操作系统隔离证明。

## 运行官方一致性测试套件

在仓库根目录执行（需 Python 3.10+、完整 Go SDK 与仓外尚不存在的输出目录）：

```text
python -B -X utf8 ci/conformance/run.py ../be-conformance
python -B -X utf8 ci/conformance/run.py ../be-conformance-full --with-python-rates
```

- 已有构建好的 `be` 时可用 `--be 路径` 复用，避免重复编译。
- 已有 `python_rates/run.py` 与 `refusals.py` 输出时，可改用 `--rates DIR` 和 `--refusals DIR` 核对现有证据。
- 三语言的[批量版本检查](../../examples/scripts/release_batch/README.md)需另外准备原生依赖，在生成记录的同一环境传入 `--batch DIR`。它可以与两项费率记录组合使用。
- 汇总写入 `<out>/summary.json`，各协议子结果包含 `ok`、`seconds` 及范围说明（`p4_isolation` 显式标记 `scope: "rule-level-conformance"`）。
