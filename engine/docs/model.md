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

以 完整源码仓库 `examples/projects/shipping/` 下的 `bubble.json` 和 `composite.json` 为准。发布清单可以用资产 ID 引用同一份清单里的定义。解析后，每个位置和每个自定义测试都指向完整版本。输入清单、源码目录和本地绝对路径都不参与运行期分发。使用 `be releases shipping` 观察共用与分叉，使用 `be inspect north/threshold` 定位北区的具体决定。

## 三个观察角度

1. **选择**。`be inspect .` 只展开根的直接声明。每个子位置有 `id`、`ref`，可选 `dir` 和 `open`。`be inspect north` 返回接口、挂载与相连端点。`be history` 保留发布和生效的区别，同根回退也有新操作记录。
2. **装配**。一个 Bubble 由 Go 包实现，或者由内部位置与连线组合实现。`give` 提供，`need` 需要，`verify` 承担专用验证。组合对外提供的端口，在内部必须找到实现。它从外部需要的端口，在内部可给孩子使用。沿包含关系有限展开，接线只选提供者。分支、实例状态、调用先后由 Go 代码决定。
3. **验证**。`be graph` 由选中源码和生成调用导出生产导入、测试专用导入、闭包及输入指纹。`--preview` 显示预期影响和本次验证范围。一个未改动的包也可能因为没有可用证据而需要重验。验证失败时，先找 `verification.failed`，再用 `units` 与 `claims` 回查位置和责任方。

## 位置无关封装

把 `selection` 从 `internal` 搬到 `internal/selection`，改变的是父级的 `slots[].dir`。`selection/model` 的作者写普通 Go 导入。已封装的版本在导入字面量中用 `"be:boundary"` 指向逻辑目标。声明该名字的组合用 `{"name":"boundary","slot":"boundary"}` 把它绑定到本组合中的相对位置。导出时，适配器把它还原成当前模块的 Go 包路径。这个例子中的包落在 `internal/boundary`，换过目录后同一份存储源码可以导出不同的 Go 字节。

每个声明 `targets` 的组合都有自己的名字表。查找从最近一层开始，也在这一层结束。上层若要使用内部的类型包，必须显式命名目标位置。外部测试导入自己时使用保留名 `be:self`。重复挂载按位置展开，两个相同版本的包仍有各自的 Go 类型身份。端口接线、消费者的测试和架构要求继续由原持有者决定。逻辑名字不授予文件权限，也不能替代一次测试。

首次把物理导入换成逻辑目标会产生新版本。此后改父级目录、连线或包含关系时，没有改声明和源码的子组件保留原引用。移动一个子树会改变原父级、新父级及需要更新引用的祖先。一次联合提案先核对所有前值，再自底向上对每个受影响位置的最终对象求一次摘要。读取外来对象、校验快照和恢复仍需独立核验摘要。

`be view` 的 `sources` 按版本记录存储字节，`files` 按路径记录原生导出，`graph.packages` 描述实际编译输入。目录变化可能使包名、传递闭包和生成调用发生变化。证据仍须匹配原生输入、环境和真实事件。移回原布局时，最近一次成功构建保留的同位置同版本旧包记录有机会再次命中。强制执行、验证失败或环境变化都可能使旧记录失效。见[命令示例](cli.md#移动已有组件)。

## 引擎本身

在引擎快照恢复出的工程中运行 `be inspect .`。根固定组合与独立位置，根目录持有模块声明和指南。表中的函数名可直接用于搜索。

| 要改变的决定 | 位置和入口 | 先读哪条路径 |
|---|---|---|
| 兼容替换 | `selection/compat.Compatible`、`command/compat.Compatible` | [选择判断](../internal/compat/choice.go)、[公开类型](../internal/boundary/choice.go)、[Go 身份](../internal/emit/semantic.go) |
| 哪个选择变成新版本 | `selection/model.Reference`、`SelectMany` | [模型](../internal/model/assets.go)、[联合选择](../internal/model/batch.go) 重建必要的祖先 |
| 端点在哪里相遇 | `graph.Expand` | [展开与接线](../internal/graph/wiring.go) 拒绝包含环、缺失提供者与错误方向 |
| 规则归谁 | `policy.Attach`、`EditBinding` | [端口挂载](../internal/policy/contracts.go)、[准入操作](../internal/policy/admission.go)、[验证职责](../internal/policy/meta.go) |
| 应该生成哪些调用 | `emit.Render` | [文件与调用](../internal/emit/emit.go)、[原生包装](../internal/emit/wrappers.go)、[观察归属](../internal/emit/groups.go) |
| 哪些字节可以读写 | `tree.ReadDraft`、`PlanFiles` | [特定位置读回与三值比较](../internal/tree/worktree.go)、[接入](../internal/tree/intake.go) |
| 什么必须重跑 | `verification/verify.Targets`、`TestResults` | [依赖输入](../internal/verify/index.go)、[判定](../internal/verify/plan.go)、[执行](../internal/verify/run.go) |
| 生效和中断后怎么办 | `repository/store.OpenRepo`、`Recover` | [选版提交](../internal/store/repo.go)、[证据](../internal/store/evidence.go)、[恢复](../internal/store/recovery.go) |
| 来源操作与闭包是否一致 | `repository/provenance.Ledger`、`Selection` | [来源投影与分叉](../internal/provenance/history.go)、[差集与清单](../internal/provenance/difference.go) |
| 归档和交换怎样落地 | `repository/transfer.Backup`、`Receive` | [恢复](../internal/transfer/restore.go)、[交付编排](../internal/transfer/receive.go)、[锁内入库](../internal/store/delivery.go) |
| 命令怎样串起一次提案 | `command/entry.Run` | [命令入口](../cmd/be/main.go)、[构造、验证与生效](../cmd/be/change.go) |
| 最小用例 | `fixture.Minimal`、`fixture.NativeMinimal` | [内存模型与原生源码](../internal/fixture/minimal.go)，测试可直接换一个组件 |

### 从使用位置看四个组合

```text
selection     model.Compatible → compat.Compatible
              self.Readable → model.Readable
command       entry.Compatible → compat.Compatible
repository    store.Readable → self.Readable → selection.Readable
              transfer → store → provenance  （Go 导入）
verification  verify.Parse → events.Parse
```

`selection` 给仓储提供可读格式判断。`repository` 只在装配边界声明这项需要，内部保留存储、来源判断与交付编排各自的选版和测试。`command` 保持 `go build ./cmd/be` 入口。`verification` 将进程调用、证据读回与[事件判定](../internal/verify/events/events.go)分开。事件包只读取本次传入的字节。回放仍要验证事件顺序和完成状态，不能产生本次执行的观测值。

```text
be inspect selection/compat
be inspect command/compat
be test --at repository
be test --at verification/events --quick
```

`selection` 和 `repository` 的文件都放在 `internal`。普通 `--at` 沿逻辑子树选包，并保留固定观察器和验证器。`--quick` 只跟随相关辅助包。两者都保持整库构建。组合持有的架构规则在验证该组合或祖先时检查，根规则要在整根验证中检查。授权也按位置路径核对。Go 的直接导入仍受 Go 可见性和显式架构规则约束，组合本身不会自动隔离进程或文件。

两处 `compat` 共用一个不可变版本。导出后两个 Go 包各有源码和测试，回执按位置区分。引擎根将缺口、方向、新增需求、等价别名及异包同名五项验收绑定在 `selection/compat`，并用 `one_decision` 检查两处引用相同、两个使用方都接入对应端口。`command/compat` 的局部通过不能代替另一处的外部验收。其他项目可按各自契约独立选版。

只修改 `internal/compat` 的手写输入，先做局部验证和发布。用发布回执中的同一条完整引用联合采用。核对预览后再执行，回退也同时指定两处原引用。新增文件需要额外的 `--add`。

```text
be test --at selection/compat --quick --draft selection/compat
be publish selection/compat --preview
be publish selection/compat
be adopt selection/compat=REF command/compat=REF --preview
be adopt selection/compat=REF command/compat=REF
```

声明和实现分开，替换实现不会改变 Go 中 `Port` 的类型身份。组件选择先比身份、方向和新增需求。[Go 语法适配](../internal/gosyntax/ports.go)读取名字和签名。[语义核对](../internal/emit/semantic.go)在两个固定模块中分别解析类型。[验证计划](../internal/verify/plan.go)核对目标文件、索引和工具条件。验证端口还须满足元契约要求的固定签名。一个普通 Go 导入可能只为共享类型，也可能携带调用关系。把一个决定交给 BE 的理由是有独立的使用方要求、选版或替换需求。解析、错误处理、仓库方法和命令内部控制流仍是普通 Go。

[联合编辑](../internal/model/proposal.go)在同一基线上核对前值，[CLI](../cmd/be/plan.go) 负责收集意图。`evaluate` 把编辑落实为一个候选，读取[固定事实](../internal/verify/facts.go)，执行[架构规则](../internal/policy/architecture.go)与真实验证。最终只有 [Repo.Apply](../internal/store/repo.go) 可以推进选择。预览、个人确认及受管复核共用这条路。外部工具不持有另一个项目状态。

运行 `be inspect repository/store` 可追踪格式要求。`repository/store.Readable` 通过两层组合端口接到 `selection/model.Readable`，后者在调用私有 `readable` 之前拒绝负数。模型作者要求当前格式可读，引擎根要求未来格式被拒绝。生成文件和断言在 [model](../internal/model/) 中可见。普通 Go 导入继续承载复杂类型、方法和内部调用，`be graph` 可以观察这些依赖。只有列入端口的行为才有显式接口承诺。

## 改动路径

编辑手写文件后，`be read 位置` 给出草稿摘要。`publish` 只验证和发布指定单元，工作树草稿仍可能与当前选中版本不同。`adopt` 构造完整候选后验证消费方。声明中的提供端口变成需求端口、签名变化或新增未接需求都会阻止直接替换。要改变接口，应连同父级接线一起编辑为完整的新架构。

选择需要保留的固定版本时使用 `snapshot`。若需要连同未选中的版本、草稿与复核记录一起备份，见[恢复说明](rebuild.md)。

## 离线交付的三个边界

另一已有库可以用[离线增量](rebuild.md#向另一已有库交付)接收指定范围的发布对象与来源操作。

1. `provenance` 用内存中的目录和账本判定清单、闭包差集与前驱。来源操作和本地选版各自保留历史。同包交付的两个版本可能发布于不同时间，不能据此满足联合发布要求。
2. `transfer` 读取容器、核对授权范围与确认摘要，编排归档、恢复和收发。变更封包格式或大小限制时，从这一层的读写和清单预算入手。
3. `Repo.ReadConsistent` 在写锁内提供已提交状态的独立副本。`Repo.CommitDelivery` 只暂存不可变对象，复查可变输入，再一次性登记新增引用的首次引入与独立回执。旧发布索引、当前根、工作文件和权限保持原样。采用时仍由 `Repo.Apply` 核对本地整份候选。

引擎根持有依赖禁令。生产路径从 `provenance` 经项目内其他包也不能到达 `os`、`store` 或 `transfer`。测试输入同样要避开这些依赖。`store` 不得反向依赖 `transfer`。定位违规时查看 `be inspect .` 中的绑定和 `be graph` 的导入路径。纯包的验证复用仍由实际输入、执行环境和已有证据决定。
