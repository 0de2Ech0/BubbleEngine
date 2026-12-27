# BubbleEngine

简体中文 · [English](README.md) · [![技术报告 DOI 10.5281/zenodo.25605980](https://zenodo.org/badge/DOI/10.5281/zenodo.25605980.svg)](https://doi.org/10.5281/zenodo.25605980)

**面向 AI 编程时代的软件工程新范式探索**

BubbleEngine（BE）是一款本地开发工具。你可以按行为组合代码，为每个使用位置单独选版，让使用方保留自己的验收条件。当前以 Go 为原生一等语言，导出工程无需 BE 运行时即可独立运行；同时已通过[协议 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md)在参考示例中验证了由 Go 端口托管并接入 Python、TypeScript 与 Rust 实现。

> **现有测试全都通过了。谁来发现少写了一项？**

你让 AI 编程助手给商店加一个西区，报价照北区办。助手复用了北区的实现，原有测试全部通过。可那些测试只问过北区和南区。西区订单退款后，运费也会归零吗？

在这个样例里，商店[明确要求](examples/scripts/refunds.json)**每个报价位置都必须有退款测试**。只要商店保留这条规则，即使换了开发者或 AI 助手，BE 也会在预览中指出 `west.Quote` 缺了哪项测试，并拒绝让这份不完整的修改生效。

[运行退款演示](#运行退款演示) · [只用 Go 动手试](#只用-go-动手试) · [设计与实现](engine/docs/model.md) · [技术报告与引用](#技术报告与引用) · [后续计划](#后续计划) · [发行版本](https://github.com/0de2Ech0/BubbleEngine/releases)

## 一份实现，三个地区，谁决定改动能否生效？

在 BE 中，一项可独立验证、发布和替换的行为就是一个 **Bubble**。一个 Bubble 可以由 Go 代码实现，也可以由更小的 Bubble 连接而成。

| 谁做决定 | 在商店里意味着什么 |
| --- | --- |
| 实现者发布版本 | 可以把报价拆成计费与货物检查两个组件，对外仍提供同一个报价接口。 |
| 装配者在每个位置选版 | 北区、南区和西区可以共用同一版。只给西区换版时，另两区仍用原版。 |
| 使用方持有契约 | 退款测试由商店持有。即使西区更换内部实现，商店仍可用原来的测试验收它。 |
| 引擎检查整份修改 | 把新增西区和补测放进同一份提案。BE 检查候选结构和验证结果，确认通过后两项一起生效。 |

导出的 Go 工程自带生成的测试、运行期检查和 `*_doc.md` 契约文档，无需 BE 运行时。若希望下一次增设东区时仍能发现缺测，交接时还要保留商店的覆盖规则和选版关系。见[BE 与 Git 的日常协作](docs/命令行与协作手册.md#三be-与-git-的日常协作)。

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

想自己做一次选版和回退，可以从双区运费练习开始。取得源码后，准备完整的 Go 1.27.5 或更高版本 SDK。Windows 和 Linux 的 amd64 检查使用 [engine/go.mod](engine/go.mod) 声明的最低版本。首次练习无需联网、账号、Python 或插件。只构建和运行可信源码。

在源码目录旁新建一个空目录 `be-try`。若已存在，请另选新名字，同步替换下列路径。在源码根目录运行。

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

下图是早期演示中 Atlas 展示的依赖路径。短引用仅作示意。

![Atlas 展示引擎换版时受影响的包和依赖路径](docs/atlas-impact.png)

| 想了解什么 | 从这里开始 |
| --- | --- |
| 统一产品手册 | [文档中心](docs/README.md) · [架构与编程模型](docs/架构与编程模型.md) · [命令行与协作手册](docs/命令行与协作手册.md) |
| 组合、选版和恢复 | [工程模型](engine/docs/model.md) · [固定根与恢复](engine/docs/rebuild.md) |
| 测试、运行期策略及支持范围 | [包裹商店](examples/projects/freight/README.md) · [契约与检查](engine/docs/checks.md) |
| 四大扩展协议与 Agent Skill | [协议与一致性测试](docs/协议/README.md) · [复验与 CI](ci/README.md) · [官方 Agent Skill](skills/README.md) |
| 示例总览与多组件插件样板 | [示例目录](examples/README.md) · [Atlas 源码](plugins/atlas/) · [Atlas 核验](ci/README.md#六atlas-多组件样板核验) |
| 宿主与目标平台 | [Windows 与 Linux](examples/projects/platform/README.md) |

## 技术报告与引用

[技术报告](https://doi.org/10.5281/zenodo.25605980)对比了两种商店配置。两者导出的 Go 工程中，17 个文件逐字节相同。单独预览增设西区的修改时，只有设置了覆盖规则的商店指出了遗漏的退款测试。复现这组对照实验请使用 [BubbleEngine v0.6.0-beta.1](https://github.com/0de2Ech0/BubbleEngine/tree/v0.6.0-beta.1)。

[中文 PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-zh.pdf?download=1) · [English PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-en.pdf?download=1) · [实验证据与验证脚本（ZIP）](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-evidence.zip?download=1) · [下载 BibTeX](https://zenodo.org/records/25605980/export/bibtex)

**引用本报告（APA）**

Xia, T. (2026). *BubbleEngine: Exploring a New Software Engineering Paradigm for the Era of AI-Assisted Programming — Starting with a Missing Refund Test* (Version 1.0). Zenodo. <https://doi.org/10.5281/zenodo.25605980>

## 后续计划

**优先让交接更容易。** 0.7.0-beta 的 [Atlas 可以按位置生成指南](docs/协议/01-视图与观测回执协议.md#五atlas-只读消费契约)。假设你刚接手 `west.Quote`，对照退款演示中的 `gap.guide.md` 和 `after.guide.md`。谁持有覆盖要求？采用回执能说明本次实际验证了什么？我们在检验指南对哪些任务有帮助，目前按需使用。

**0.7.0-beta 源码中的能力**

- **位置无关封装**。在引擎工作库里用 `be plan --move boundary=internal/types --out ../move.json` [预览目录调整](engine/docs/cli.md#移动已有组件)。上层调整目录或接线时，封装好的子组件保持原引用。BE 按位置还原 Go 导入，并依据实际编译输入判断能否复用测试。

- **位置文档**。`be export` 为每个使用位置生成只读 `*_doc.md`，根文档汇总规则、观察器和验证器。Go 适配器用 `be_docs/` 避开重名和嵌入资源。已有历史库可先[预览缺失文档](engine/docs/rebuild.md#补齐生成文档)。
- **引擎自组合、目录收口与 Atlas 四组件拆层**：引擎自身已组织为 `selection` / `command` / `repository` / `verification` 四个子组合，并以根规则 `one_decision` 约束 `selection/compat` 与 `command/compat` 两处使用位置同版选版。静态工程与可运行脚本统一收口至 [examples/](examples/README.md)，仓库级检查与一致性测试移入 [ci/](ci/README.md)，[plugins/atlas](plugins/atlas/) 拆为 `entry` / `analysis` / `scan` / `quality`。
- **[兼容契约](docs/内核冻结与兼容契约.md)。** 快照格式 2、回执与编辑提案 v1、[协议 01 至 03](docs/协议/README.md) 的 v1 约定构成稳定边界。见[一致性测试](ci/README.md)与[官方 Skill](skills/README.md)。
- **[固定 Go 依赖](engine/docs/checks.md#使用第三方包)。** 用 Go 准备单模块与固定的 `vendor/`。BE 追踪经过第三方包的传递导入，解释哪些包的测试输入发生变化。
- **[对照草稿性能](engine/docs/cli.md#导出原生微基准)。** 用标量输入和固定桩值导出原生 Go 基准，[交替测量两版实现](examples/scripts/bench_ab.py)，回到真实接线复核完整使用方。
- **[语言适配](docs/协议/03-语言适配器与入口覆盖协议.md)。** Go 保持端口和准入检查。可试用 [Python 费率](examples/scripts/python_rates/README.md) 或 [Python、TypeScript、Rust 批量版本检查](examples/scripts/release_batch/README.md)。每个外置程序需另行准备经过核对的运行环境。

- **[Clean 质量插件](plugins/clean/README.md)。** 对照同一版本的不同使用位置，查看哪些依赖妨碍证据复用、实际测试时间花在哪里。Clean 只读消费视图、独立签出与测试回执，和 Atlas 共用固定版本的源码度量组件，没有准入权。
- **[重跑原因](engine/docs/cli.md#为什么需要重跑)与[隔离调试](engine/docs/cli.md#隔离调试)。** `be explain` 从使用方追到变动的输入和能力限制。想知道运价为什么从 7 变成 17，可以用 `be debug` 给恢复端口注入过期错误，查看实际调用次数、部分返回值和各阶段的规则持有者。可在草稿中用 `//bed:watch` 观察标量，或保留独立 Go 工程。只对可信代码使用 `--run`。调试结果不能作为验收证据。

以下方向也在探索中，尚未排定发布计划。

- **多语言支持。** 不同宿主和工具链还能支持哪些原生投影与入口保证？
- **版本兼容性。** 哪些版本满足各个使用方的要求？按使用位置逐版对照，解释失败原因，区分检查失败、检查受阻和证据缺失。
- **契约保证。** 使用方能否分别要求样例测试、静态分析、逐次调用检查或执行环境强制限制？还要追踪子组件继承了哪些限制，以及调用方可以委托哪些操作。
- **架构演进。** 区分类型引用和实际调用，分清改名、替换与位置迁移，识别遗留、新增和复发的违规。
- **验证与复用。** 对照增量验证和全量重跑的结果。在多个位置共用同一实现的真实工程中，衡量改动、验证和回退各需多少工作。
- **平台隔离。** [协议 04](docs/协议/04-平台隔离核验接口.md) 仍是草案。公开套件覆盖委托规则，启动前的实际隔离还需要各平台独立实证。
- **社区共建。** 有关核心边界、Non-Goals，以及欢迎社区认领的方向（macOS 宿主验证与维护、存量工程渐进治理、更多语言适配器、策略包、平台沙箱、IDE 插件与外围自动化工具），见[参与说明](CONTRIBUTING.md)。

后续视实际需求，再试验第三个构建目标和大批量签出，并测量调用观测与隔离执行的成本。

## 复现指定版本

在 [Releases](https://github.com/0de2Ech0/BubbleEngine/releases) 选择要复现的版本。使用 Git 时，签出该版标签后，用 `git rev-parse HEAD` 对照发行说明里的完整提交号。开发分支可能已向前演进。

下载发行说明单列的源码 ZIP 后，可在解压前用 PowerShell 的 `Get-FileHash -Algorithm SHA256` 或 Linux 的 `sha256sum` 加上实际文件名，将结果与同名附件的摘要核对。GitHub 自动生成的源码归档另行打包，不能套用这个摘要。

## 作者、反馈与许可

[Tiange Xia](https://github.com/0de2Ech0) · [项目简史、贡献与名称说明](docs/PROJECT.md#简体中文)

欢迎通过 [GitHub Issues](https://github.com/0de2Ech0/BubbleEngine/issues)、[自愿反馈清单](CONTRIBUTING.md#试用与问题报告)或 [xyatyan@gmail.com](mailto:xyatyan@gmail.com) 分享第一次卡住的位置。反馈完全自愿，请勿附上私有代码、个人信息或完整日志。

[Apache License 2.0](LICENSE) · [NOTICE](NOTICE) · [第三方声明](THIRD_PARTY_NOTICES.md) · [参与说明](CONTRIBUTING.md)
