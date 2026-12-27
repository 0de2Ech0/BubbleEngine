# 从源码复验与 CI 说明

本目录收纳仓库级验收脚本、纯 Go 首用回归、官方协议一致性测试套件，与 `.github/workflows/check.yml` 对应。所有命令均在可信的源码根目录中执行，使用仓外尚不存在的独立输出目录，不要传入个人身份文件。最低 Go 版本见 [engine/go.mod](../engine/go.mod)（需含编译、链接、汇编和 `vet` 的完整 SDK，无需预装 BE）。

返回：[产品文档导航](../docs/README.md) · [示例目录总览](../examples/README.md)

## 一、目录内容

| 路径 | 作用 |
| --- | --- |
| `first_test.go` | 纯 Go 首用回归：无预装 BE、无 Python，端到端复验双区运费练习与缺 `vet` 诊断 |
| `check.py` | 检查引擎、Atlas、Clean、Guard 的构建、vet、测试和快照，预览引擎目录重排，实跑单版本验证器草稿、业务示例与离线交换 |
| `diagnostics.py` | 由 `check.py` 调用。核对输入变化、能力冲突、调试轨迹、原生交接、草稿标记和引擎根的调试依赖禁令 |
| `conformance/run.py` | 四大扩展协议一致性测试套件（`p1_receipt`、`p2_contracts`、`p3_language`、`p4_isolation`） |
| `conformance/delegation.py` / `delegation.json` | 协议 04 的规则级委托矩阵与 6 类探针反例 |
| `conformance/calls.go.txt` | 协议 02 注入真实目标函数调用计数的测试模板 |
| `conformance/embed.go.txt` | 协议 03 对照接入前后 `string` 与 `embed.FS` 的真实输出 |
| `conformance/portable.py` | 协议 03 验证父级改线、目录重排、双向导入、静态资产和跨模块复挂后的原生运行 |
| `fixed_vendor.py` | 从本机 Go SDK 取两个固定包，在独立工程中核对依赖图、局部失效、复用和传递禁令 |
| `conformance/batch.py` 与 `test_batch.py` | 核对两次投影、运行材料、工具、选版、逐项拒绝、导出和回退 |
| `conformance/records.py` 与 `tariff.py` | 重新读取原始回执、费率选版、订单覆盖计数与拒绝现场 |
| `conformance/test_evidence.py` | 协议 03 的证据回归，覆盖混用入口、订单、调用计数、程序摘要和拒绝阶段 |

## 二、只用 Go 运行首用回归

```text
go test -count=1 -v ci/first_test.go
```

测试会记录平台、Go 版本与可得的 Git 提交，在临时目录构建 BE，清空 `PATH`/`GOROOT` 验证独立 `be version`，再仅把 Go SDK 的 `bin` 放在 `PATH` 上，直接从 `examples/projects/shipping/` 起步，逐步核对发布、采用、商店要求、回退拒绝、解除单项要求后的导出，以及缺少 `vet` 时的诊断。日志中嵌套 BE 命令退出 3 代表预期拒绝。若源码包不含 Git 元数据，请另记压缩包 SHA-256 与来源提交。

## 三、检查引擎、三个插件、快照与示例

同时安装多个 Go 版本时，把符合 [engine/go.mod](../engine/go.mod) 要求的完整 SDK 的 `bin` 放在 `PATH` 最前。如设置了 `GOROOT`，请确认它指向同一套 SDK。检查脚本以 `GOTOOLCHAIN=local` 运行，固定依赖样例从这套 SDK 的 `src/cmd/vendor` 读取 `semver` 和 `errgroup`。可在仓库根目录用相同环境执行 `go version` 和 `go env GOROOT` 核对。日常终端若使用 `GOTOOLCHAIN=auto`，在 `engine/` 下看到的版本可能不同。

使用 Python 3.10+ 标准库，目标目录须在仓外且尚不存在：

```text
python -B -X utf8 ci/check.py ../be-check
```

主要检查项：

- 对 `engine`、`plugins/atlas`、`plugins/clean`、`plugins/guard` 分别执行构建、`vet`、测试，并与 `roots/*.bubble` 逐文件比对；
- 从引擎快照生成 `compat.md` 和 `command-compat.md`，核对两个 `compat` 位置的同版引用、各自的声明使用方、引擎根约束与断言编号；
- 用 Atlas 查看 `scan.Inspect`，检查 `atlas/internal/analysis` 的测试复用，并向生产与测试草稿注入禁止导入，确认执行前即被根规则拒绝且现场不变；
- 重跑纯 Go 练习、退款演示（含移除插件副本后的强制复验）及[离线交换](../docs/命令行与协作手册.md#四离线归档与增量交换)；
- 在临时引擎库中强制验证 `repository/provenance` 与 `verification/events` 并核对复用，拒绝单边切换 `compat`，检查选测只覆盖目标组合及其相关验证，同时逐次注入 `os`、`os/exec`、`store`、`transfer` 违规导入与反向依赖，确认根规则拦截。
- 在双区运费项目上导出带契约及裸实现的原生微基准，核对错误预期确实失败，原项目与证据不变。另用 SDK 所附的固定依赖实测导入和架构拒绝。
- 从嵌套布局只读预览同时移动 `selection`、`repository` 和 `boundary`，逐位置核对版本、存储源码和生成转发包的导入。确认工作树与选版不动后，实测单版本验证器草稿。

结果写入 `<out>/summary.json`。失败时先查看 `step` 与 `failure`；输出目录可能含本机路径，分享前请筛选。

## 四、运行官方协议一致性测试集

```text
python -B -X utf8 ci/conformance/run.py ../be-conformance
python -B -X utf8 ci/conformance/run.py ../be-conformance-full --with-python-rates
```

说明：

- 可传 `--be 路径` 复用已构建的 `be`（CI 中复用 `ci/check.py` 产出的同一可执行文件）。
- 已有 `examples/scripts/python_rates/run.py` 和 `refusals.py` 输出时，改传 `--rates DIR` 和 `--refusals DIR`。请在同一主机上保留完整目录与匹配的解释器。检查会读回快照、原始日志、探针计数和各项拒绝前后的选版。
- `summary.json` 的 `beSHA256` 指向本次实际程序。`protocols.p3_language.evidence` 分开记录正例和拒绝用例的来源。`executed` 表示本次套件执行，`recorded` 表示读取已生成的记录，`not run` 表示未检查。旧版 `refusals.json` 若缺少逐项程序摘要，请用同一程序重跑七项拒绝。
- `p4_isolation` 显式标注 `scope: "rule-level-conformance"`，仅验证委托判定规则，不替代操作系统级隔离证明。

### 在本机核对两个非 Go 端口

按[批量版本检查](../examples/scripts/release_batch/README.md)准备三个依赖归档和工具，再在源码根目录执行。下例使用 Linux 路径，Windows 请将 `be` 换成 `be.exe` 并使用 PATH 中的 `python.exe`。所有运行都使用 `ci/check.py` 构建的同一份工具。

```sh
python3 -B -X utf8 -m unittest discover -s ci/conformance
python3 -B -X utf8 examples/scripts/python_rates/run.py ../be-dual --be ../be-check/bin/be --dual
python3 -B -X utf8 examples/scripts/python_rates/refusals.py ../be-rejected --be ../be-check/bin/be
python3 -B -X utf8 examples/scripts/release_batch/exercise.py ../be-batch --be ../be-check/bin/be --cache ../batch-cache
python3 -B -X utf8 ci/conformance/run.py ../be-all --be ../be-check/bin/be --rates ../be-dual --refusals ../be-rejected --batch ../be-batch
```

`--batch` 会读回实物并用相同 BE 展开静态视图。它核对每次运行记录的结果，不能替代 `exercise.py` 的实际执行。只运行默认命令时，`evidence.releaseBatch` 保持 `not run`。

## 五、CI 流水线配置

[check.yml](../.github/workflows/check.yml) 从 [engine/go.mod](../engine/go.mod) 读取最低 Go 版本，在 `ubuntu-latest` 与 `windows-latest` 各运行一个离线作业（关闭 Go 代理、校验和库与工具链自动下载，`CGO_ENABLED=0`）：

1. `ci/check.py`；
2. `examples/scripts/python_rates/run.py`（Linux 加 `--dual`）；
3. Linux 额外运行 `examples/scripts/python_rates/refusals.py`（7 类拒绝反例）；
4. `ci/conformance/run.py` 复用同一份 `be` 与上述跨语言证据；
5. 核对工作树无意外改动或未跟踪文件。

两个作业均检查回执判定器。在手动触发时可选 `batch`。选中后 Linux 作业额外配置 Node 24，使用跑机的 Rust 工具链，联网下载并校验三个已登记的依赖归档，随后离线运行三种语言的适配器，并把记录传入同一次一致性核验。常规推送及拉取请求不下载这三个归档。

竞态测试（`-race`）、完整自举、异机恢复与独立开发者试用另行记录。

## 六、Atlas 多组件样板核验

在仓库根目录（假设源码目录名为 `source`，可信 `be`、`atlas` 已在 `PATH` 中，输出路径空闲）：

```text
be view --snapshot roots/atlas.bubble --out ../atlas-view.json
atlas ../atlas-view.json --at scan.Inspect --checkout plugins/atlas --guide ../atlas-guide.md
mkdir ../atlas-model
cd ../atlas-model
be open ../source/roots/atlas.bubble
be test --force
be test
```

确认指南列出声明使用方 `entry.Inspect`，`scan` 与 `quality` 之间无直接导入，且第二次 `be test` 中 `example.org/be-atlas/internal/analysis::` 开头的必验项从 `passed` 进入 `reused`（`entry`、`scan`、`quality` 仍须实跑）。核对签出前不要把编译好的二进制放进 `plugins/atlas/` 目录内。

## 七、跨语言实验与 `reviewed.json` 维护纪律

改动 `engine/internal/emit`（含包装或 `*_doc.md` 生成逻辑）后，若 `examples/scripts/python_rates/consumer/boundary_test.go` 的 `TestEntryInventory` 报 `unreviewed zz_bubble.go` 或 `unreviewed south_doc.md`：

1. 对照单、双入口生成差异（SHA-256 覆盖完整字节，含注释和空白）；
2. 人工审阅确认入口、观察器、委托与文档内容仍符合要求；
3. 对于 `south_doc.md`，装配脚本（`examples/scripts/python_rates/boundary.py`）会先将文档中唯一的南区引用替换为 `carrier@REF` 并与 `reviewed.json` 中的模板摘要核对，通过后再由使用方固定含本机真实引用的完整文档 SHA-256；
4. 仅在人工审阅通过后更新 [reviewed.json](../examples/scripts/python_rates/consumer/reviewed.json) 并重跑两种配置。**严禁从候选输出自动刷新清单。**

## 八、Clean 质量诊断

公开检查会独立构建 [Clean](../plugins/clean/README.md)，从其快照重开并对照强制与热跑。`clean` 只给建议，CI 核验的是建议的依据。`review` 的全部必验项须可复用，复用记录不能带入上次耗时。`quality` 在 Atlas 和 Clean 里必须引用同一不可变版本。两者原生导出各自独立，不需要兄弟目录或插件运行时。

在独立目录中用 `be view --snapshot ENGINE_SNAPSHOT --out engine.json` 和 `clean engine.json --at selection/compat --md -` 查看一个真实位置。报告应列出 `command/compat` 这个同版位置及本地使用方，缺少实跑回执时耗时未知。CI 还会向 Clean 的受限位置逐条注入生产和测试导入，核对对应的根规则在运行测试前拒绝草稿。

## 九、解释与隔离调试

`diagnostics` 汇总 [诊断检查](diagnostics.py)。在引擎独立副本只改 `selection/compat`，`be explain` 应解释 `selection/model` 收到的影响，保留另一使用位置并指出 `one_decision`。用单函数模式运行格式判断，随后逐字节核对工作树、历史和证据。每条调试边界都用生产及测试导入分别触发，要求在启动 Go 进程前按原规则名和位置拒绝。

在运价工程分别验证超重、裸实现、过期、恢复失败、错误缓存值和复合错误。对照保留工程的原生 `TestBubbleDebug`，检查桩没有拉入实际缓存实现。在商店工程中验证草稿标记的物理行号，拒绝发布和带副作用的参数，再将观察点替换为空行，核对普通验证可以复用。
