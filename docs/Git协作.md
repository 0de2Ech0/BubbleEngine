# BE 与 Git 的日常协作

Git 保存一组可一起审阅、克隆和回退的文件。BE 在本地选择固定版本，检查使用方要求，展开能直接编译的源码。一次可交付的 Git 提交应当能从其中的快照重新导出同一份源码。快照还可能记下源码看不见的变化，例如架构契约。

| 模型 | 提交的普通源码 | 同一提交的固定根 |
|---|---|---|
| 引擎 | `engine/` | `roots/engine-0.6.bubble` |
| 浏览器 | `plugins/atlas/` | `roots/atlas.bubble` |
| 契约编辑器 | `plugins/guard/` | `roots/guard.bubble` |

**不要提交本机工作库、身份、缓存或整份日志。** 快照包含可达源码、配置和资源。提交前检查其中的业务数据。历史、未选版本、权限设置和未发布草稿要单独保管。保留完整本机状态时先停止写入，备份工作目录、`.bubble` 和单独的身份资料。Guard 的组记录只在对应变更成功后保存，用于今后的冲突核对和批量移除。审查其中的参数再决定是否共享。

若要保留未选版本、草稿或来源操作，请先看[私有归档与离线交换](离线交换.md)。提交给 Git 的快照仍只保留选定根及其可达对象。私有归档、基线、增量包和身份文件请留在仓外。

## 从干净签出开始

下文假定本地克隆目录名为 `next`，同级还有写入空间，命令从 `next` 执行。工具名代表可信程序的实际路径，构建见[首页](../README.md)。Windows 可在 PowerShell 7 中调用 `& $be …`。输出文件名和新目录须空闲，后续操作遇到非预期退出就停止核对。

```text
git status --short --branch
git rev-parse HEAD
be view --snapshot roots/engine-0.6.bubble --out ../base.json
atlas ../base.json --checkout engine --pr ../base.md --json ../base-check.json
```

读 `checkout`。`matched` 与 `total` 应相等，`drift` 为空，`extra` 和 `special` 为零。核对命令成功只说明完成分析。修改、缺失和类型变化会在报告中按路径列出。额外文件只有数量，必要时运行 `git status --short --untracked-files=all`。在 Windows 保留 Git 中的字节和换行，遵守仓库的 `.gitattributes`。不要让编辑器批量换行或重写生成文件。

```text
mkdir ../work
cd ../work
be open ../next/roots/engine-0.6.bubble
be --human status --files
be --human inspect compat
be where internal/compat/choice.go
```

此时 `work` 是一个新的模型工程，可直接修改。`next/engine` 保持普通源码签出。无需在 Git 根执行 `be init`。若保留了旧的模型工作库，切换 Git 分支不会替它推进选择。先核对固定根和文件，必要时从新分支的快照再开一个空目录。打开受管项目的快照不会迁移授权和审批历史，需要在新的本地环境重新明确协作关系。

## 日常修改与提交

在 `work` 修改 `internal/compat/choice.go` 和针对性测试。编辑前记录 `be inspect compat` 给出的完整 `data.ref`。假设这次只改该处已有文件。

```text
gofmt -w internal/compat/choice.go internal/compat/choice_test.go
go test -count=1 ./internal/compat
be test --draft compat
be publish compat --preview
be publish compat
be adopt compat=REF --preview
be adopt compat=REF
be --human status --files
be test --force
be export ../out
be snapshot ../next.bubble
```

- `REF` 用刚发布的 `data.ref` 全文替换。发布后原选择保持。采用预览中核对 `changes`、`affected`、`forecast` 和所有撤回项。若需回退，先用相同的采用步骤预览旧引用。任何旧版仍要通过当前要求。
- 新文件在发布时加 `--add compat:文件名`。多个位置一次联合发布和采用。需要连同槽位、接线或要求一起改时使用[联合提案](工具协议.md)。受管工程按当前权限提交提案，复核和生效由获授权的成员完成。
- 核对 `out`，它只含已选内容。保留无关草稿。对新导出运行普通 `go build ./...`、`go vet ./...` 和 `go test -count=1 ./...`。也可以只用普通 Go 先探索，再把审过的手写差异放回对应模型工程发布。

回到 `next` 比较。`git diff --no-index` 有差异时返回 1，读完每处差异后再继续。

```text
cd ../next
git diff --no-index -- engine ../out
be view --before roots/engine-0.6.bubble --snapshot ../next.bubble --out ../pair.json
atlas ../pair.json --checkout ../out --html ../pair.html --pr ../pair.md
```

核对后将 `out` 中确认过的变化同步到 `engine/`，包括测试、受管资源和相关生成文件，明确处理已删除的文件。将 `next.bubble` 放到 `roots/engine-0.6.bubble`。保护既有手改，避免用目录覆盖解决冲突。纯规则改动可能只更新快照。再次核对真实签出，再暂存本次的路径。

```text
atlas ../pair.json --checkout engine --json ../staged-check.json
git add -- engine/internal/compat/choice.go engine/internal/compat/choice_test.go roots/engine-0.6.bubble
git diff --cached --stat
git diff --cached --check
git diff --cached -- engine
git status --short
```

示例只列出两个手写文件。以核对后的实际改动为准。确认暂存区没有无关内容或遗漏，再做本地 `git commit`。在说明中列出旧根与新根、直接编辑的位置、连带更新的祖先、受影响包、验证及回退结果。`pair.md` 可作为 PR 摘要，先检查敏感信息。Atlas 不会创建 PR 或向外发送内容。

## 跨提交评审和冲突

要独立复核上一次产品变更，可以用 `git archive --format=zip --output=../prior.zip OLD roots/engine-0.6.bubble` 取出旧快照。把 `OLD` 换成已知的提交或本地标签，解包到新目录 `../prior`。用 `be view --before ../prior/roots/engine-0.6.bubble --snapshot roots/engine-0.6.bubble --out ../review.json` 比较，再用 `atlas ../review.json --checkout engine --pr ../review.md` 核对右侧源码。固定快照不带重验成本。若附上 `--receipt`，要核对根、环境、范围和模式。

1. 先把共同基线、双方固定根、手写差异和未跟踪草稿分开保留。比较基线到两边的位置、选择、公开端口及契约变化。普通 Git 合并只用于人能检查的源码与文档。
2. 不手合 `.bubble`、生成文件或固定摘要。选择要保留的当前根，在新目录打开。若另一边只换了独立的位置，可在那侧用 `be snapshot 新文件 完整子引用`，在当前侧用 `be publish 位置 --snapshot 新文件` 引入。若两边都改同一资产，先整理手写语义，再发布新版本。
3. 以当前选择重新生成提案，核对参数、持有者、撤回与权限，重新验证、复核和采用。旧提案的基线、确认摘要及回执不能移用。遇到不能共同满足的要求，保留双方现场，请需求持有者决定。
4. 重新导出和核对，再将原生文件和快照一同解决到 Git 暂存区。中断发生在 BE 写入期间，先按[恢复说明](../engine/docs/rebuild.md)检查已提交记录与 `be recover`。Git 回退不会恢复 BE 证据或覆盖本机身份。
