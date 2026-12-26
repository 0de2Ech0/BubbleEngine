# 同一张费率表的两种用法

在仓库根目录运行。本次排练使用本地 `be` 和 Go 1.27.5。请挑两个不存在的工作目录。导出到工程之外。

```powershell
$spec = (Resolve-Path examples/projects/rates/market.json).Path
New-Item -ItemType Directory -Path market | Out-Null
Push-Location market
be init $spec
be --human inspect north
be inspect north
be inspect south
be test --force
be export ../rates-go
Pop-Location
Push-Location rates-go
go test -count=1 ./...
go run ./cmd/shop
Pop-Location
```

看 `north/zz_bubble.go` 与 `south/zz_bubble.go`。两处 `ref` 相同，调用者的策略不同。`Rate(region, grams int) (int, error)` 由普通 Go 调用。标准错误中的诊断列出本次尝试号、位置、持有者、规则和阶段。`watch` 是这份配方显式选用的观察组件。`Before` 提取一个范围判断，`Observe` 无返回值。移除诊断绑定不改变其他策略的判定，依赖诊断的示例测试也需相应调整。

| 地区 | 北区行为 | 南区行为 |
|---|---|---|
| 0 | 直接返回费率 | 同左 |
| 1 | 两次忙，缓存过期，取 17 后检查 | 一次忙，保留部分值 7 与原错 |
| 2 | 测试在第一次失败后使 `ready.txt` 就绪，第二次得到 22 | 不重试 |
| 3 | 两次忙，使用缓存 23 | 一次忙 |
| 4 | 缓存给出 −4，后置拒绝并保留 −4，不能再取 17 | 一次忙 |
| 5 | 恢复失败，保留 7、忙和没有路线两条原因 | 一次忙 |
| 6 至 11 | 无路线、取消、截止、权限拒绝、负数结果或混合原因都不重试 | 同左 |

许可来自 [carrier](carrier/rate.go) 的 [端口声明](market.json)。`busy` 对应 [domain](domain/) 的有类型错误常量，作者允许重复，最多三次。只有北区在失败时选择实际重试责任，`maxAttempts` 含首次。`cached` 只有在 `cache.Last` 报自己允许处理的 `expired` 时才尝试下一项。替换缓存无需修改报价调用方。`with.order` 只在同一持有者、端口和阶段内排序。多个规则要显式给出正整数且不重号。

用 `be --human inspect north` 检查顺序与持有者。可在独立的练习目录给南区挂不同规则。若报价链上已有自动重试责任，再加一层重试时装配应拒绝。

[只把南区计费换成 Python](../../scripts/python_rates/README.md) 是独立实验。它从这份配方另建工程，逐入口核对 50,001 克的订单在计费前被拒绝，再用 Go 版回退。这里的原生示例仍只需 Go 和 BE。
