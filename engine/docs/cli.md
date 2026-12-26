# 命令、回执与协作

在含 `.bubble` 的工程根运行操作。`be` 代表你实际使用的程序路径。命令参数中的位置以 `/` 分级，`.` 表示项目根，`north/threshold` 表示北区的门槛组件。身份使用小写英文字母开头，后接小写字母、数字或下划线。位置和文件路径是两件事，传入 `where` 的路径相对于工程根，按 `/` 分隔。

## 最短工作流

| 我想做什么 | 命令 | 确认什么 |
|---|---|---|
| 查看程序 | `be version`、`be help` | 程序摘要、编译平台、快照格式和命令列表 |
| 迁移完整工作库 | `be backup --preview`、`be backup 新文件` | [私有归档](rebuild.md#迁移私有工作库)的范围、未完成提案、字节数、SHA-256 |
| 检查和恢复归档 | `be archive 文件`、`be restore 文件 新目录 --sha256 摘要` | 从独立可信渠道取得摘要。恢复后按本机策略重新验证 |
| 补齐旧库的生成文档 | `be repair-docs --preview`、`be repair-docs --expect 摘要` | [核对缺失路径与归属](rebuild.md#补齐生成文档)。受管库限所有者操作 |
| 报告接收端已有对象 | `be baseline 新文件 --have 完整引用` | 可重复 `--have`，也可单选 `--all` 或 `--empty` |
| 逐项预览交付 | `be bundle 基线 --target 完整根 --history 起:止 --allow 完整引用` | [离线增量](rebuild.md#向另一已有库交付)的允许范围、依赖、来源、字节数。可省略历史范围 |
| 写出包 | 上一行加 `--out 新文件 --confirm 预览确认值` | 核对完整包摘要与来源库编号 |
| 预览入库 | `be receive 基线 增量包 --from 来源库编号 --sha256 摘要` | 分别核对可信来源、内容一致性、复用、新增、分叉与可选根 |
| 确认入库 | 上一行加 `--confirm 接收确认值`，再看 `be deliveries` | 来源记录与本地历史分列。选版另用 `adopt` |
| 建立项目 | `be init <仓库根目录>/examples/projects/shipping/bubble.json` | 在空目录验证、选中并展开根 |
| 接入既有 Go 工程 | `be import ../source --id shop --preview` | 核对 `packages`、`excluded`、来源指纹 `files` 和新增路径 `generated`。每个生成项列出 `slot` 与 `sha256`，都计入 `digest` |
| 确认接入 | `be import ../source --id shop --expect 摘要` | 同样输入重读。可在另一个空目录或原项目内操作，首次建议用副本 |
| 查看位置 | `be inspect north`、`be releases shipping` | 固定版本、实际连线、内外部挂载、使用位置与发布批次 |
| 查看工作树 | `be status --files`、`be where north/shipping.go` | 修改、缺失、被改动的生成段、未受管路径及文件归属 |
| 预览草稿 | `be read north`、`be test --draft north` | 限定读入一个位置，其余使用已选版。测试范围默认整个项目 |
| 单独发布 | `be publish north` | 返回 `ref`。组合实现加 `--tree` 才读其子树 |
| 明确增加文件 | `be publish north --add north:notes.md` | 文件名相对归属位置，可多次指定。缺少受管文件会拒绝 |
| 更换架构实现 | `be publish north --from <仓库根目录>/examples/projects/shipping/composite.json` | 先用 `be test --draft north --from <仓库根目录>/examples/projects/shipping/composite.json` 核实新实现。发布也可用 `--snapshot 文件` |
| 联合采用 | `be adopt cart=完整引用 price=完整引用` | 每个位置一次，禁止祖先和后代重叠，整个候选共同生效 |
| 回退 | `be adopt north=旧的完整引用` | 用当前使用方要求验证历史实现。`be adopt .=旧根引用` 会列出整棵旧架构各位置将失去的外部要求并拒绝切换 |
| 引入独立项目 | `be mount tax ../tax.bubble` | 组合根需要空闲的位置名。接入范围见[支持表](checks.md) |
| 换提供者 | `be derive north my_shipping`、`be replace north 完整引用` | 只允许显式开放的位置，派生先发布新身份并保留来源，替换仍核对兼容性 |
| 留下交付物 | `be export ../go-src`、`be snapshot ../project.bubble` | 目标必须尚不存在，交付内容取自选中版本 |
| 查看记录 | `be history`、`be graph` | 成功操作与当前验证依赖。已发布的记录不会随回退删除 |

如需开放某个位置，在父级清单的对应位置加入 `"open":true`。普通 `adopt` 要求同一资产身份。派生限 Go 提供者，新身份在全部已发布版本中都应空闲，`derivedFrom` 为来源引用。需要回到另一资产身份时仍使用 `replace`。导出时来源标记可保留，来源历史须另存。

## 另一台机器能用吗

从可信的已选版本执行 `be snapshot project.bubble`。下列命令只读取固定快照。`invoice` 代表含 Go main 的位置。Windows 和 Linux 各支持 amd64、标准 Go 工具链、关闭 cgo。交付优先选两端支持的 `GOAMD64=v1`。SDK、宿主工具、指令级别及目标参与环境摘要。

```text
be --human target --snapshot project.bubble --for linux/amd64
be --human target --snapshot project.bubble --for linux/amd64 --build invoice --out ship
be --human target --snapshot project.bubble --for linux/amd64 --test
```

首条给出文件和必验测试。加 `--before old.bubble` 对比同一目标的输入。`rebuild`、`recheckSources` 分别解释生产构建与目标源码变化。`affected` 还计入所有者版本。它们都不能断言已有充分证据。

第二条编译各包和测试，再将主程序写入工程外一个新目录。目标为 Linux 时输出 `app`，Windows 为 `app.exe`。运行前请核对收发双方的摘要和输入。第三条要求实际的 Linux amd64 宿主，必须有可执行测试。异端拒绝。对 Windows 测试时改成 `windows/amd64`。`state` 为 `planned`、`built` 仅表示已计划、已构建。只有 `tested` 表示本次目标实跑通过，`unsupported`、`blocked`、`failed` 分别表示未支持、受阻和实跑失败。检查命令成功与否仍看 `ok` 和退出码。快照实跑不写入任何工作库，也不代替正式采用。

## 如何读 JSON

默认情况下，除帮助外，命令向标准输出写一个 JSON 对象。交互操作可加前置选项，如 `be --human inspect north` 或 `be --human test`。中文摘要用短引用方便阅读，部分命令仍显示展开的结构。自动化、审阅与精确复制引用请保留默认输出。`schema` 为 1，`ok` 表示本次请求是否成功。成功退出 0，结果在 `data`。业务拒绝和参数、输入或执行错误退出 3，含 `error`，已有的诊断保留在 `data`。无法写出结果时退出 1。使用者按字段名取值，忽略新增字段。没有事件的列表可能是 `null` 或空数组。引用和批次均按完整字符串传递。

```json
{"schema":1,"ok":false,"error":"status [--files]"}
```

`publish`、`adopt`、`derive`、`replace`、`mount`、`bind`、`unbind`、`adopt-check` 都接受 `--preview`。查看 `base`、`candidate`、`changes`、`affected`、`rules` 和 `writes`。发布时 `writes` 为空，`candidate` 是用于检验组合关系的试算根，正式发布返回的 `selections` 才是本次可供选择的版本。

切换整个项目或一棵子树时，`data.lost` 按持有位置列出会丢失的使用方要求。例如 `north/regional on charge.Quote` 表示北区组合对计费组件的要求。即使仅换北区，移除持有者、换掉其身份或改变测试参数也可能丢失承诺。作者指向 `self.*` 的检查随实现版本变化。

- 整根切换用 `be adopt .=完整引用 --preview`。若会丢失外部要求，预览即拒绝。局部预览仍可查看候选，需检查 `lost` 和 `blocked`。仅凭候选确认摘要不能推进选择，也不能暂存这种提案。
- 要保留要求，发布仍带有原声明的版本再预览。若确实撤回，个人项目可用 `be unbind north regional`，或用 `be plan --unbind north=regional --out ../drop.json` 生成带精确前值的提案，由有权者按下文流程确认或复核。切换整个持有者和编辑该持有者的挂载会重叠，先处理挂载再从新基线预览切换。架构监督另需专门的撤回确认。

`forecast` 在当前环境读取已有证据，`wouldRun` 列出预计需要执行的测试，`reusable` 给出预计可以复用的观察。正式命令仍要重新判断。实际结果在 `verification`，单独 `be test` 直接返回这份对象。`claims[].binding` 省略的 `input` 或 `want` 都按 0 读取。

| 字段 | 含义 |
|---|---|
| `affected`、`required` | 影响包和本次必验用例，两个范围可能不同 |
| `ran`、`passed`、`reused` | 实际开始、实际通过、从相同输入的已完成记录复用 |
| `notRun`、`unconfigured` | 在选择外的用例、没有观察到用例的包 |
| `failed`、`skipped`、`blocked` | 失败、跳过、未获得所需结论。强制检查存在这些结果时不能准入 |
| `units`、`claims` | 每个包的版本、原因、证据摘要，以及每份契约的挂载者、参数和观察结果 |
| `processes`、`build` | 本轮的 Go 驱动参数、耗时和退出码，以及构建决定 |

`be test --at north` 选择该位置的验证范围。`--internal`、`--external` 互斥。默认使用当前选中版本，草稿须用 `--draft 位置` 显式代入。`--force` 强制重新执行目标测试。`--timeout 60s` 设置单轮验证期限，默认三分钟。验证时在独立临时目录执行构建和测试，均带 `-trimpath` 以便复用编译缓存。测试另带 `-count=1`，强制重跑时也允许复用编译产物。依赖 `runtime.Caller` 返回绝对源码路径的项目不在支持范围内。

顶层必验按用例统计，实跑与复用还包含子测试事件，不能直接相加。证据复用按包的实际依赖闭包判断。构建和每个包各自最多保留同一环境下两套不同输入的成功记录。命中不延长顺序，执行前整项撤下，拒绝、取消和过期不得恢复旧成功。强制重验不读取旧结果。依赖 `os`、`time`、`go/parser` 或未归类的包时，相关测试会重跑。例如 `parser.ParseFile` 的源码参数为 `nil` 时能直接读文件，即使调用者没有导入 `os`。只用解析器处理内存字节的包也按这个保守规则处理。可信工程须保证可复用测试在固定输入下可重复，不依赖临时路径、调度顺序或隐含时钟。主动复验这类行为时使用 `--force`。

## 一份提案里做几件事

想让商店同时增加渠道和指定测试，可从已选区域复制一个位置，再把已有契约复制给新目标。以下命令假定商店已有 `north_refund`。所有文档写到工作目录之外的新路径。

```text
be plan --slot west=north --out ../channel.json
be --human change ../channel.json
be plan --from ../channel.json --copy .:north_refund=west.Quote:west_refund --out ../complete.json
be change ../complete.json --preview
```

`plan` 写的是提案。检查完整的 `proposal.edits`，尤其是文件的新字节、挂载的前后值与作用域。`changes` 区分直接变化与祖先引用，`writes` 列出将变化的工作文件。`affected` 是输入受影响的包。`forecast` 只作预测。顶层 `blocked` 表示这份预览存在未解决的要求，即使预览命令本身成功，也不能采用。规则拒绝可在 `architecture` 中定位到持有者、规则版本、位置及端口。

确认完整差异后，在个人工程运行 `be change ../complete.json --confirm DIGEST`，把 DIGEST 换成最后一次合法预览的 `data.digest`。受管工程改用 `--stage DIGEST`，随后由另一位有权成员依次运行 `proposal`、`review`、`apply`。授权范围、身份修订、当前选择、操作历史、原文件与验证结果都要重新核对。变更中混入一处不满足条件的请求，整批不会部分生效。若收到 `committed` 和 `pending`，说明已跨过可见点，需先执行 `be recover`。

已有架构监督的撤回、替换或筛选条件变化还需单独确认。先核对 `withdrawals` 和 `withdrawDigest`。确认时给对应正式命令增加 `--withdraw DIGEST`。受管项目由当前所有者复核时确认。变更基线后重新预览，不沿用旧摘要。`published/1` 等规则仍按当前选择裁决。

`be view --out ../current.json` 输出固定选择的只读视图。可选 `--plan FILE`、`--from REF --to REF`。无工作库时用 `be view --snapshot NEW --before OLD --out ../diff.json`，不假定存在任何历史测试证据。Atlas 可读取视图生成离线页和本地评阅摘要。Guard 从视图生成与手工同格式的提案。验证、发布、采用、回退均无需安装这两个程序。

## 移动已有组件

引擎快照已封装。用支持 `targets` 的本版 BE 在独立目录打开快照后，可以只读预览一次重排。提案文件和视图都放在工作库之外。

```text
be plan --move selection=internal/selection --move repository=internal/repository --move boundary=internal/types --out ../move.json
be view --plan ../move.json --out ../move-view.json
be change ../move.json --preview
```

检查 `changes` 中的 `beforeDir` 和 `afterDir`、`writes`、`publicChanges`、`architecture`、`claims` 与 `forecast`。上例应只有根更换引用。外部 Go 调用者可能需要更新导入。确认可接受后再按上一节用 `--confirm` 或 `--stage` 提交整个提案。预览期间工作树保持原样。

| 提案选项 | 含义 |
| --- | --- |
| `--move SLOT=DIR` | 只改物理目录。`DIR` 相对于直接父级，`.` 表示与父级同目录。禁止两个当前生效的 Go 包占用同一目录 |
| `--relocate OLD=NEW[:DIR]` | 把固定引用放进已有组合下的新位置。省略目录会保留原 `dir` 声明，原来使用默认目录时随新位置名变化。同步更新覆盖该位置的目标和同父级的直接连线 |
| `--target OWNER:NAME=SLOT`、`--untarget OWNER:NAME` | 在 `OWNER` 的名字表中声明、更换或移除一个目标。右侧位置相对于 `OWNER`。首次声明会开启独立作用域 |
| `--link OWNER:NEED=GIVE`、`--unlink OWNER:NEED` | 按需求端编辑父级连线。例如 `--link .:south.Rate=low.Rate` |

跨父级移入、移出时要显式处理两侧接线和使用方的挂载。移动不能把已有目标带出其声明范围。编辑都以原选择为基线。`--file` 的新 Go 文件使用提案完成后的原生导入，可以和 `--target`、`--move` 在同一提案中使用。`--from` 已载入的提案文件内容保留其存储表示。重复版本的去向有歧义时，视图保留新增与删除两条记录。未改位置名的目录调整始终按该位置对比。

## 把原有项目封装一次

接入未受管的 Go 工程时使用 `be import ../src --id shop --portable --preview`，核对后以相同参数把 `--preview` 换成 `--expect DIGEST`。不带 `--portable` 的接入仍使用原有表示。

原有工作库先保留快照、核对 `be status --files`。下列命令以已选根为输入，未采用的工作文件不会混进转换。`REF` 是发布返回的完整引用。

```text
be test --draft . --portable
be publish . --portable --preview
be publish . --portable
be plan --portable REF --out ../pack.json
be change ../pack.json --preview
```

提案必须精确重建发布结果。转换外部观察器时，提案会列出使用方的挂载更新。类型端口的 `portPaths` 只允许解析后整个接口保持一致的写法变化。架构规则或筛选参数换版时要逐条比较新旧实际目标，再按上文处理额外的 `--withdraw` 确认。仅在没有这些联动要求时才可直接预览 `be adopt .=REF --preview`。有评审要求的项目沿用原授权和独立复核。

用 `be plan --portable OLD_REF --out ../back.json` 可以对精确对应的两个已发布根作反向转换。后续另有开发时，先核对回退目标和影响，不会自动猜测应当抛弃哪些改动。参见[恢复说明](rebuild.md#封装前后如何交接)。

## 从个人工程进入受管协作

在可信设备和一个专用副本里练习。先创建工程以外的私有目录。以下名字分别指不同操作者的资料文件，不能共用。每个终端只为当前进程设置 `BE_IDENTITY` 为自己的文件绝对路径。Windows 示例为 `$env:BE_IDENTITY = (Resolve-Path ../private/owner.json).Path`。Linux 示例为 `export BE_IDENTITY="$PWD/../private/owner.json"`。

1. 所有者执行 `be team init owner ../private/owner.json`，再选用所有者身份。保管好文件，进入受管模式后没有命令把原仓直接降回个人模式。
2. 所有者执行 `be team grant lin rates north ../private/lin.json` 和 `be team grant qi check north ../private/qi.json --review`。授权可用 `--limit` 和 `--test-limit` 分别约束生产与测试。参见[能力上限](checks.md)。本次引入的能力不能超过编辑者与复核者各自的上限。必须用安全的本机方式让各自持有人取得对应文件。`be team` 显示当前身份和范围。
3. Lin 在自己的终端执行 `be draft north ../lin-edit`，获得 `data.draft`。草稿只包含该位置的手写文件。编辑其中已有文件，执行 `be stage 草稿编号`，记录 `data.stage`。此时工作树和选中版本未变。
4. Qi 在另一个终端用 `be proposal 暂存编号` 阅读差异，`changedBase64` 按文件保存原始前后字节。检查完再用 `be review 暂存编号` 独立强制验证。由同一复核者执行 `be apply 暂存编号`，最终写入点再次核对当前授权、基线、输入和复核记录。
5. 采用前若要求版本已经发布（`published/1`），普通复核对尚未发布的版本会报告规则和目标。复核者确认发布意图后可执行 `be review 暂存编号 --publish`。这会独立强制验证并在本机发布整份候选及其可达版本，回执的 `published` 是已发布的候选根。当前选择与文件保持原样。随后 `be apply 暂存编号` 仍要重新检查采用规则、基线、授权、复核和文件。普通 `review` 不发布。
6. 所有者可用 `be team narrow lin north/threshold` 缩小已授权子树，前提是该位置存在。`be team revoke lin` 撤权。撤权、变更范围、重授、基线移动或草稿变化都会使不再匹配的提交失效。保留原草稿，按新授权和新基线重新准备。

受管模式提供本地流程约束。持有身份文件的人可以使用相应身份。能读本机文件的人可以看到已交付的源码和可能的草稿内容。能直接改写仓库的系统账户不受 CLI 身份检查隔离。操作系统权限、文件保护、身份交接和备份由使用者负责。
