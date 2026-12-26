# 示例与演练目录总览

从阶段 2 起，仓库不再保留易混淆的顶层 `samples/` 目录；所有面向用户的示例统一收口在本目录下，按「静态工程/配方」与「可运行脚本/实验」清晰分层。仓库级 CI 与协议一致性测试已移至 [ci/](../ci/README.md)。

返回：[产品文档导航](../docs/README.md) · [快速上手](../docs/快速上手.md)

## `projects/`：静态示例工程与配方

| 目录 | 说明 |
| --- | --- |
| `projects/shipping/` | 双区运费示例唯一真相源（`be` 二进制不再内嵌副本，直接 `be init` 使用） |
| `projects/freight/` | 包裹商店与退款覆盖规则（[说明](projects/freight/README.md)） |
| `projects/rates/` | 同版不同策略费率样例与最低报价架构要求（[说明](projects/rates/README.md)） |
| `projects/platform/` | Windows 与 Linux 双目标跨平台样例（[说明](projects/platform/README.md)） |
| `projects/reports/` | 结算单报表与配方样例（[说明](projects/reports/README.md)） |
| `projects/four/` | 四组件联动精简夹具（`cart`/`price`/`stock`，用于 `demo.py engine` 切换对比） |
| `projects/architecture/` | 独立架构规则 JSON 示例（`avoid.json`、`decision.json`） |

## `scripts/`：可运行演示脚本与专题实验

| 路径 | 用途 | 运行示例 |
| --- | --- | --- |
| `scripts/demo.py` | 三段一键演示（`shop` / `rates` / `engine`） | `python examples/scripts/demo.py shop ../be-shop` |
| `scripts/refunds.json` | `freight` 商店退款覆盖规则绑定（`demo.py shop` 使用） | 见[快速上手 · 演练 3](../docs/快速上手.md#演练-3新增渠道时谁负责测试退款缺测与-guard-联合提案) |
| `scripts/single/` | 仅保留最近一套证据的 `verify` 替代实现（`demo.py engine` 使用） | 见[快速上手 · 演练 2](../docs/快速上手.md#演练-2引擎换掉自己的证据实现自举与回退) |
| `scripts/exchange.py` | 全量私有归档 vs 三批增量交换、分叉、反向补齐演练 | `python -B -X utf8 examples/scripts/exchange.py ../be-transfer` |
| `scripts/receive.py` | 多库分别预览、逐项确认与 `--only` 单库重试辅助脚本 | 见[离线归档与增量交换](../docs/命令行与协作手册.md#四离线归档与增量交换) |
| `scripts/python_rates/` | 跨语言参考实验：仅将 `south.Rate` 替换为 Python 子进程并校验入口闭合与 7 类拒绝（[说明](scripts/python_rates/README.md)） | `python -B -X utf8 examples/scripts/python_rates/run.py ../be-south` |
| [`scripts/release_batch/`](scripts/release_batch/README.md) | Python、TypeScript、Rust 在同一批量检查端口上的替换、移动、导出和回退 | 先校验依赖归档，再用 `exercise.py` 离线运行 |
| [`scripts/bench_ab.py`](scripts/bench_ab.py) | 对照选版和单位置实现草稿 | 在[微基准范围](../engine/docs/cli.md#导出原生微基准)内交替实测，结果仅供筛选 |

> `demo.py`、`exchange.py` 与 `python_rates/*.py` 均只写入你指定的仓外新目录；`receive.py --confirm` 会向 `--library` 显式指定的既有目标库写入已确认的增量对象与回执。请仅对可信源码与目标库执行。
