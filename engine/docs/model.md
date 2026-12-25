# 从一个位置读到一次决策

一个 Bubble 代表一项可以一起理解、验证、发布和替换的行为。`id` 表示它是谁。`id@摘要` 固定了该版的声明、文件字节和所依赖的版本。父级选择的是固定引用。同一个引用可以出现多次，工作草稿和费率按位置区分。

```text
项目持有 shop@…
  ├─ north → shipping@组合版
  │    ├─ threshold → 门槛判断
  │    └─ charge → 计费
  ├─ south → shipping@Go版
  ├─ low   → standard@…    给 north.Rate 提供每单费率
  ├─ high  → remote@…      给 south.Rate 提供每单费率
  └─ orders → orders@…     需要两处的 Quote 和 Eligible

商店的 north3000 测试 ──→ north.Quote ──→ casecheck@….Verify
                                          ├─ guard
                                          └─ compare
```

以 `be example sample` 输出的 `bubble.json` 和 `composite.json` 为准。发布清单可以用资产 ID 引用同一份清单里的定义。解析后，每个位置和每个自定义测试都指向完整版本。输入清单、源码目录和本地绝对路径都不参与运行期分发。使用 `be releases shipping` 观察共用与分叉，使用 `be inspect north/threshold` 定位北区的具体决定。

## 三个观察角度

1. **选择**。`be inspect .` 只展开根的直接声明。每个子位置有 `id`、`ref`，可选 `dir` 和 `open`。`be inspect north` 返回接口、挂载与相连端点。`be history` 保留发布和生效的区别，同根回退也有新操作记录。
2. **装配**。一个 Bubble 由 Go 包实现，或者由内部位置与连线组合实现。`give` 提供，`need` 需要，`verify` 承担专用验证。组合对外提供的端口，在内部必须找到实现。它从外部需要的端口，在内部可给孩子使用。沿包含关系有限展开，接线只选提供者。分支、实例状态、调用先后由 Go 代码决定。
3. **验证**。`be graph` 由选中源码和生成调用导出生产导入、测试专用导入、闭包及输入指纹。`--preview` 显示预期影响和本次验证范围。一个未改动的包也可能因为没有可用证据而需要重验。验证失败时，先找 `verification.failed`，再用 `units` 与 `claims` 回查位置和责任方。

## 引擎本身

在引擎快照恢复出的工程中运行 `be inspect .`。根固定以下位置，根目录持有模块声明和指南。表中的函数名可直接用于搜索。

| 要改变的决定 | 位置和入口 | 先读哪条路径 |
|---|---|---|
| 兼容替换 |  `compat.Compatible` | [选择判断](../internal/compat/choice.go)、[公开类型](../internal/boundary/choice.go)、[Go 身份](../internal/emit/semantic.go) |
| 哪个选择变成新版本 | `model.Reference`、`SelectMany` | [模型](../internal/model/assets.go)、[联合选择](../internal/model/batch.go) 重建必要的祖先 |
| 端点在哪里相遇 | `graph.Expand` | [展开与接线](../internal/graph/wiring.go) 拒绝包含环、缺失提供者与错误方向 |
| 规则归谁 | `policy.Attach`、`EditBinding` | [端口挂载](../internal/policy/contracts.go)、[准入操作](../internal/policy/admission.go)、[验证职责](../internal/policy/meta.go) |
| 应该生成哪些调用 | `emit.Render` | [文件与调用](../internal/emit/emit.go)、[原生包装](../internal/emit/wrappers.go)、[观察归属](../internal/emit/groups.go) |
| 哪些字节可以读写 | `tree.ReadDraft`、`PlanFiles` | [特定位置读回与三值比较](../internal/tree/worktree.go)、[接入](../internal/tree/intake.go) |
| 什么必须重跑 | `verify.Targets`、`TestResults` | [依赖输入](../internal/verify/index.go)、[判定](../internal/verify/plan.go)、[执行](../internal/verify/run.go) |
| 生效和中断后怎么办 | `store.OpenRepo`、`Recover` | [选版提交](../internal/store/repo.go)、[证据](../internal/store/evidence.go)、[恢复](../internal/store/recovery.go) |
| 来源操作与闭包是否一致 | `provenance.Ledger`、`Selection` | [来源投影与分叉](../internal/provenance/history.go)、[差集与清单](../internal/provenance/difference.go) |
| 归档和交换怎样落地 | `transfer.Backup`、`Receive` | [恢复](../internal/transfer/restore.go)、[交付编排](../internal/transfer/receive.go)、[锁内入库](../internal/store/delivery.go) |
| 命令怎样串起一次提案 | `entry.Run` | [命令入口](../cmd/be/main.go)、[构造、验证与生效](../cmd/be/change.go) |
| 最小用例 | `fixture.NativeShop` | [内存商店](../internal/fixture/shop.go)，测试可直接换一个组件 |

两处真实的升级都经过同一个实现。在已打开的引擎工程里运行 `be --human inspect compat`。生成的 Go 转发函数在两个调用方各自的 `zz_bubble.go` 中。引擎根持有缺口、方向、新增需求、等价别名及异包同名五项外部测试，另有禁止依赖 os、Go 语法与工具执行的架构要求。导入即使经共享位置间接引入，也会阻止正式采用。

```text
选择组件    model.selectAt ──→ model.Compatible ─┐
                                               ├→ compat.Compatible → 诊断
替换验证器  entry.adoptCheck → entry.Compatible ─┘
                   ↑                         ↑
            boundary.Port  是双方与判定实现都引用的共享类型
```

声明和实现分开，替换实现不会改变 Go 中 `Port` 的类型身份。组件选择先比身份、方向和新增需求。[Go 语法适配](../internal/gosyntax/ports.go)读取名字和签名。[语义核对](../internal/emit/semantic.go)在两个固定模块中分别解析类型。[验证计划](../internal/verify/plan.go)核对目标文件、索引和工具条件。验证端口还须满足元契约要求的固定签名。一个普通 Go 导入可能只为共享类型，也可能携带调用关系。把一个决定交给 BE 的理由是有独立的使用方要求、选版或替换需求。解析、错误处理、仓库方法和命令内部控制流仍是普通 Go。

[联合编辑](../internal/model/proposal.go)在同一基线上核对前值，[CLI](../cmd/be/plan.go) 负责收集意图。`evaluate` 把编辑落实为一个候选，读取[固定事实](../internal/verify/facts.go)，执行[架构规则](../internal/policy/architecture.go)与真实验证。最终只有 [Repo.Apply](../internal/store/repo.go) 可以推进选择。预览、个人确认及受管复核共用这条路。外部工具不持有另一个项目状态。

还可从 `be inspect store` 追踪。`store.Readable` 需要 `model.Readable`，后者在调用私有 `readable` 之前拒绝负数。模型作者要求当前格式可读，引擎根要求未来格式被拒绝。生成文件和断言在 [model](../internal/model/) 中可见。普通 Go 导入继续承载复杂类型、方法和内部调用，`be graph` 可以观察这些依赖。只有列入端口的行为才有显式接口承诺。

## 改动路径

编辑手写文件后，`be read 位置` 给出草稿摘要。`publish` 只验证和发布指定单元，工作树草稿仍可能与当前选中版本不同。`adopt` 构造完整候选后验证消费方。声明中的提供端口变成需求端口、签名变化或新增未接需求都会阻止直接替换。要改变接口，应连同父级接线一起编辑为完整的新架构。

选择需要保留的固定版本时使用 `snapshot`。若需要连同未选中的版本、草稿与复核记录一起备份，见[恢复说明](rebuild.md)。

## 离线交付的三个边界

另一已有库可以用[离线增量](rebuild.md#向另一已有库交付)接收指定范围的发布对象与来源操作。

1. `provenance` 用内存中的目录和账本判定清单、闭包差集与前驱。来源操作和本地选版各自保留历史。同包交付的两个版本可能发布于不同时间，不能据此满足联合发布要求。
2. `transfer` 读取容器、核对授权范围与确认摘要，编排归档、恢复和收发。变更封包格式或大小限制时，从这一层的读写和清单预算入手。
3. `Repo.ReadConsistent` 在写锁内提供已提交状态的独立副本。`Repo.CommitDelivery` 只暂存不可变对象，复查可变输入，再一次性登记新增引用的首次引入与独立回执。旧发布索引、当前根、工作文件和权限保持原样。采用时仍由 `Repo.Apply` 核对本地整份候选。

引擎根持有依赖禁令。生产路径从 `provenance` 经项目内其他包也不能到达 `os`、`store` 或 `transfer`。测试输入同样要避开这些依赖。`store` 不得反向依赖 `transfer`。定位违规时查看 `be inspect .` 中的绑定和 `be graph` 的导入路径。纯包的验证复用仍由实际输入、执行环境和已有证据决定。
