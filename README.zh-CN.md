# BubbleEngine

简体中文 · [English](README.md) · [![技术报告 DOI 10.5281/zenodo.25605980](https://zenodo.org/badge/DOI/10.5281/zenodo.25605980.svg)](https://doi.org/10.5281/zenodo.25605980)

**让 AI 可以大胆改代码，让项目自己记得哪些东西不能改坏。**

BubbleEngine（BE）是一款本地开发工具。你在使用组件的地方，用契约和测试写下它必须满足的要求。以后无论谁来替换实现，BE 都会在变更生效前检查这些要求。

> **现有测试全都通过了。谁来发现少写了一项？**

你让 AI 编程助手给商店加一个西区，报价照北区办。助手复用了北区的实现，原有测试全部通过。可那些测试只问过北区和南区。西区订单退款后，运费也会归零吗？

在这个样例里，商店[明确要求](examples/scripts/refunds.json)**每个报价位置都必须有退款测试**。只要商店保留这条规则，即使换了开发者或 AI 助手，BE 也会在预览中指出 `west.Quote` 缺了哪项测试，并拒绝让这份不完整的修改生效。

[核心能力](#核心能力) · [运行退款演示](#运行退款演示) · [只用 Go 动手试](#只用-go-动手试) · [用 BE 打开 BE 自身与接入 AI 助手](#用-be-打开-be-自身与接入-ai-助手) · [技术报告与引用](#技术报告与引用) · [后续计划](#后续计划) · [v0.7.0-beta 发行版](https://github.com/0de2Ech0/BubbleEngine/releases/tag/v0.7.0-beta)

## 核心能力

`0.7.0-beta` 已冻结内核。BE 原生支持 Go，导出的工程可独立运行。示例按照[协议 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md)通过 Go 端口接入了 Python、TypeScript 和 Rust 实现。

- **行为组合、位置独立选版与使用方契约。** 一项可独立验证、发布和替换的行为就是一个 **Bubble**（可由 Go 代码实现，也可由更小的 Bubble 连接而成）。导出后的 Go 工程自带生成测试、运行期检查和只读 `*_doc.md`，脱离 BE 也可原生构建运行。
- **位置无关封装（`be:` 逻辑导入）。** 用 `be plan --move` / `--link` 调整目录或重接线时，未编辑子组件的源码一字不改、内容哈希严格不变；BE 按使用位置还原 Go 导入并生成只读 `*_doc.md`（冲突或嵌入资源撞名时自动切至 `be_docs/`）。
- **半展开隔离调试与原生微基准（`be debug` / `//bed:watch` / `--bench`）。** 无需展开全仓即可单函数隔离复现、注入失败桩，查看真实调用次数、部分返回值与各阶段规则持有者。草稿观测点 `//bed:watch` 在正式发布前自动受拦；`be debug --bench` 导出零轨迹 `b.Loop()` 微基准，配合 [bench_ab.py](examples/scripts/bench_ab.py) 交替对比两版实现。调试与测速均为建议性质，不能替代正式验收。
- **可解释影响、增量复用与人机协作生态。** `be explain` 从使用方追到变动的输入与能力冲突。只读插件 [Atlas](plugins/atlas/)（架构图与交接指南）、[Clean](plugins/clean/README.md)（共享版本、复用阻塞与耗时分析）与起草插件 `Guard` 均无采用权；配套[官方 Agent Skill](skills/README.md) 让 AI 编程助手在契约围栏内协作。
- **固定 Go 依赖与跨语言协议（Protocol 01–03 v1）。** 支持单模块固定 `vendor/` 传递追踪与 `-mod=vendor` 导出（当前为保守纯 Go 子集，见[支持范围](engine/docs/checks.md#使用第三方包)）。[协议 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md) 在 Go 端口后实证接入 [Python 费率](examples/scripts/python_rates/README.md)与 [Python / TypeScript / Rust 批量版本检查](examples/scripts/release_batch/README.md)（含入口清单闭合与反例拒绝；每个外置实现需另行准备核对过的运行环境）。
- **自举且已冻结的精干内核。** BE 引擎自身已组织为 `selection` / `command` / `repository` / `verification` 四个子组合，并以根规则 `one_decision` 约束两处 `compat` 同版选版。[兼容契约](docs/内核冻结与兼容契约.md)固定了快照格式 `2`、CLI 回执与提案 `schema/version: 1` 及协议 `01–03 v1` 边界。

| 谁做决定 | 在商店里意味着什么 |
| --- | --- |
| 实现者发布版本 | 可以把报价拆成计费与货物检查两个组件，对外仍提供同一个报价接口。 |
| 装配者在每个位置选版 | 北区、南区和西区可以共用同一版。只给西区换版时，另两区仍用原版。 |
| 使用方持有契约 | 退款测试由商店持有。即使西区更换内部实现，商店仍可用原来的测试验收它。 |
| 引擎检查整份修改 | 把新增西区和补测放进同一份提案。BE 检查候选结构和验证结果，确认通过后两项一起生效。 |

若希望下一次增设东区时仍能发现缺测，交接时还要保留商店的覆盖规则和选版关系。见[BE 与 Git 的日常协作](docs/命令行与协作手册.md#三be-与-git-的日常协作)。

下图是早期演示中 Atlas 展示的依赖路径。短引用仅作示意。

![Atlas 展示引擎换版时受影响的包和依赖路径](docs/atlas-impact.png)

## 运行退款演示

在可信项目的源码根目录运行以下命令。需要完整 Go SDK 和 Python 3.10+，Linux 可用 `python3`。输出目录必须尚不存在。构建与验证会以你的本机权限执行项目代码。

```sh
python examples/scripts/demo.py shop ../be-shop
```

脚本先演示 BE 怎样拒绝缺少测试的修改，再补上测试，让两项修改一起生效。在 `../be-shop/` 下，按顺序打开以下文件。

| 文件 | 看什么 |
| --- | --- |
| `gap.html` | 在 Atlas 中从 `west.Quote` 追到商店声明的 [退款要求](examples/scripts/refunds.json)。 |
| `gap.guide.md`、`after.guide.md` | 用[交接指南](docs/协议/01-视图与观测回执协议.md#五atlas-只读消费契约)查漏测位置、要求持有者、提案、实跑回执及导出测试。 |
| `denied.json` | 单独增加西区时，BE 拒绝了修改。脚本会核实西区目录没有写入，历史也没有增加。 |
| `joint.json` | Guard 参照北区案例拟出第二份提案。比较两项编辑，看看谁持有新增的测试。 |
| `after.html` | 查看 BE 确认采用后的变化。Atlas 展示结果，Guard 起草修改，两者都不能批准修改。 |

最后，脚本移除练习目录里的两个插件副本，强制复验，再将工程导出到 `native/`，用普通 Go 测试和运行。汇总见 `result.json`。原来的订单入口仍然只询问北区和南区。

```text
350 g / north 535 / south 935
```

西区由新增的退款测试调用。你也可以在[快速上手](docs/快速上手.md)中逐步执行演示，查看每次预览与确认的区别。

## 只用 Go 动手试

想自己做一次选版和回退，可以从双区运费练习开始。准备完整的 Go 1.27.5 或更高版本 SDK（Windows 和 Linux `amd64` 检查使用 [engine/go.mod](engine/go.mod) 声明的最低版本）。首次练习无需联网、账号、Python 或插件。只构建和运行可信源码。

你可以通过两种方式获取 `be`：

1. **直接下载预编译包**：前往 [v0.7.0-beta Release](https://github.com/0de2Ech0/BubbleEngine/releases/tag/v0.7.0-beta) 下载对应平台（`windows-amd64` / `linux-amd64`）压缩包与 `BubbleEngine-0.7.0-beta-source.zip`；或
2. **从源码编译**：在源码目录旁新建空目录 `be-try`（若已存在请换名），在源码根目录运行：

```text
go version
go -C engine build -trimpath -buildvcs=false -mod=readonly -o ../../be-try/ ./cmd/be
```

**Windows · PowerShell 7**

```powershell
Set-Location -LiteralPath ../be-try
./be.exe --human version
```

**Linux · Shell**

```sh
cd ../be-try
./be --human version
```

核对 BE 版本、宿主平台、Go 版本和快照格式。留在 `be-try`，打开[双区运费任务单](docs/快速上手.md#第一部分第一次用-be只用-go双区运费练习)。试着只降低北区的免邮门槛，再看看商店的一条新要求能否阻止回退。

[双区运费示例](examples/projects/shipping/)是唯一真相源（`be` 二进制不再内嵌新手教程）。完成首次尝试后，可从源码根目录[重放回归检查](ci/README.md)。

## 用 BE 打开 BE 自身与接入 AI 助手

发行源码包的 `roots/` 目录包含引擎和三款插件的公开快照（`engine-0.6.bubble`、`atlas.bubble`、`clean.bubble`、`guard.bubble`，格式为 `2`）。快照不含私有 `.bubble/` 工作库、身份资料或历史验证结论。

解压源码包后，从 `BubbleEngine-0.7.0-beta/` 的上一级目录运行以下命令。确保 `be` 和可选的 `atlas` 在 `PATH` 中。视图和 HTML 文件会写到新工作库之外。

```sh
mkdir be-engine-work && cd be-engine-work
be open ../BubbleEngine-0.7.0-beta/roots/engine-0.6.bubble
be --human inspect
# 可选：用 Atlas 生成只读架构视图
be view --out ../engine-view.json
atlas ../engine-view.json --checkout . --html ../engine.html
```

**配合 AI 编程助手使用：** 仓库内置了[官方 Agent Skill](skills/bubbleengine/SKILL.md)（架构师与受限开发者工作流及协议速查），可直接挂载到日常使用的 Coding Agent 中，让助手按 BE 契约围栏协作。

## 继续探索

回到源码根目录。以下演示也需要 Python 3.10+ 和完整 Go SDK，各自使用尚不存在的输出目录。

```sh
python examples/scripts/demo.py rates ../be-rates
python examples/scripts/demo.py engine ../be-engine
python -B -X utf8 examples/scripts/exchange.py ../be-transfer
```

- **同版，不同策略。** [费率样例](examples/projects/rates/README.md)让两个位置共用同一实现。看看服务繁忙时，谁会重试、谁会立即返回部分结果。
- **让引擎修改自己。** 比较 `../be-engine/impact.html` 的影响预估与 `verified.html` 的实际结果。脚本更换验证证据的保留策略，再用新版引擎回退。此演示会多次完整构建。
- **离线交换。** [离线交换演练](docs/命令行与协作手册.md#四离线归档与增量交换)对比完整私有恢复和三次分批入库。跟踪一个未选版本、一次零新增对象的回退、双方分叉和反向补齐。接收方自行决定是否采用。演练只用合成样例。

| 想了解什么 | 从这里开始 |
| --- | --- |
| 统一产品手册与兼容边界 | [文档中心](docs/README.md) · [架构与编程模型](docs/架构与编程模型.md) · [命令行与协作手册](docs/命令行与协作手册.md) · [内核冻结与兼容契约](docs/内核冻结与兼容契约.md) |
| 组合、选版和恢复 | [工程模型](engine/docs/model.md) · [固定根与恢复](engine/docs/rebuild.md) |
| 测试、运行期策略及支持范围 | [包裹商店](examples/projects/freight/README.md) · [契约与检查](engine/docs/checks.md) |
| 四大扩展协议与 Agent Skill | [协议与一致性测试](docs/协议/README.md) · [复验与 CI](ci/README.md) · [官方 Agent Skill](skills/README.md) |
| 示例总览与外围插件 | [示例目录](examples/README.md) · [Atlas 源码](plugins/atlas/) · [Clean 质量插件](plugins/clean/README.md) · [Atlas 核验](ci/README.md#六atlas-多组件样板核验) |
| 宿主与目标平台 | [Windows 与 Linux](examples/projects/platform/README.md) |

## 技术报告与引用

[技术报告](https://doi.org/10.5281/zenodo.25605980)对比了两种商店配置。两者导出的 Go 工程中，17 个文件逐字节相同。单独预览增设西区的修改时，只有设置了覆盖规则的商店指出了遗漏的退款测试。复现这组对照实验请使用 [BubbleEngine v0.6.0-beta.1](https://github.com/0de2Ech0/BubbleEngine/tree/v0.6.0-beta.1)。

[中文 PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-zh.pdf?download=1) · [English PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-en.pdf?download=1) · [实验证据与验证脚本（ZIP）](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-evidence.zip?download=1) · [下载 BibTeX](https://zenodo.org/records/25605980/export/bibtex)

**引用本报告（APA）**

Xia, T. (2026). *BubbleEngine: Exploring a New Software Engineering Paradigm for the Era of AI-Assisted Programming — Starting with a Missing Refund Test* (Version 1.0). Zenodo. <https://doi.org/10.5281/zenodo.25605980>

## 后续计划

`0.7.0-beta` 的内核能力与兼容边界已冻结（详见[内核冻结与兼容契约](docs/内核冻结与兼容契约.md)）。接下来优先收集真实试用反馈，并与社区共同推进以下开放方向（尚未排定发布计划）：

- **macOS 宿主实机验证与维护。** 当前维护者暂无 Mac 实机，欢迎有设备的开发者协助验证文件锁、导出、中断恢复与构建差异。
- **多语言生态与一等语言演进。** 现阶段可按[协议 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md)扩展更多语言适配器与传输桥；待收集真实跨语言反馈后，在 `v0.8+` 规划面向纯非 Go 工程的外部语言 Driver 协议。
- **平台隔离（协议 04）。** [协议 04](docs/协议/04-平台隔离核验接口.md) 仍是草案，当前公开套件覆盖委托规则；启动前的实际操作系统沙箱隔离需要各平台独立实证。
- **存量工程渐进治理与生态工具。** 包括大型存量仓库迁入治理、按使用位置逐版对照的兼容性检查、领域验证器与三相策略包、IDE 插件、PR 审阅机器人与外围自动化工具。

有关核心边界、Non-Goals 与详细认领说明，见[参与说明](CONTRIBUTING.md)。后续亦会视实际需求试验第三个构建目标和大批量签出，并测量调用观测与隔离执行的成本。

## 复现指定版本

在 [Releases](https://github.com/0de2Ech0/BubbleEngine/releases) 选择要复现的版本。使用 Git 时，签出该版标签后，用 `git rev-parse HEAD` 对照发行说明里的完整提交号。开发分支可能已向前演进。

下载发行说明单列的源码 ZIP 后，可在解压前用 PowerShell 的 `Get-FileHash -Algorithm SHA256` 或 Linux 的 `sha256sum` 加上实际文件名，将结果与同名附件的摘要核对。GitHub 自动生成的源码归档另行打包，不能套用这个摘要。

## 作者、反馈与许可

[Tiange Xia](https://github.com/0de2Ech0) · [项目简史、贡献与名称说明](docs/PROJECT.md#简体中文)

欢迎通过 [GitHub Issues](https://github.com/0de2Ech0/BubbleEngine/issues)、[自愿反馈清单](CONTRIBUTING.md#试用与问题报告)或 [xyatyan@gmail.com](mailto:xyatyan@gmail.com) 分享第一次卡住的位置。反馈完全自愿，请勿附上私有代码、个人信息或完整日志。

[Apache License 2.0](LICENSE) · [NOTICE](NOTICE) · [第三方声明](THIRD_PARTY_NOTICES.md) · [参与说明](CONTRIBUTING.md)
