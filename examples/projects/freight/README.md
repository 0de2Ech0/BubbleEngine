# 包裹商店

同一份运费实现最初安装在北区和南区，商店分别持有价格、受限货物和退款明细的期望。报价端口接收 `Order` 和 `Zone`，返回 `Charge`、`Breakdown` 和 `error`。另一个端口 `Dispatchable` 直接接收包裹切片并返回布尔值。包裹、报价和明细都来自同一个 Go 包。

在这个目录旁边新建空工作目录，以下命令假定可在 PATH 中找到 `be` 和普通 Go。

```powershell
$sample = (Get-Location).Path
New-Item -ItemType Directory ../counter | Out-Null
Set-Location ../counter
be init "$sample/shop.json"
$old = (be inspect north | ConvertFrom-Json).data.ref
$new = (be publish north --from "$sample/split.json" | ConvertFrom-Json).data.ref
be adopt "north=$new" --preview
be adopt "north=$new"
be inspect north
go run ./cmd/shop
go test -count=1 ./...
be adopt "north=$old"
```

输出应为 `350 g / north 535 / south 935`。展开北区可以跟到 `tariff.Calculate` 与 `screen.Dispatchable`。南区依然用原 Go 实现。外部使用者只调用这两个位置的公开函数。

## 如何读契约

- `cases.Input` 依据用例号构造普通 Go 值。1 和 2 是两档价格，3 需要人工复核，4 为退款。业务调用只发生一次。使用方的 `Observe` 用 `errors.Is` 识别领域错误，保留运费、重量、明细之和、件数和拒绝类别。其他错误照实报错。
- `receipt.Verify` 只获得用例号、命名整型事实和期望值。核对缺失字段、拒绝和自身异常的例子随契约发布。测试绑定固定了观察者和验证器各自的引用。名称 `receipt` 或 `cases` 仅供配方内解析。
- 运行时 `Before` 先数包裹，空单不会进入报价。报价成功后 `After` 核实实际价格，负数连同错误返回。业务失败跳过后置检查，按 `%w` 保留原因和部分结果。切片等引用按调用时的 Go 语义共享，观察函数须遵循不修改约定。不会自动复制或回滚业务副作用。
- `checkout.TestPhases` 再用回调计数、不同重量和错误链验证真实调用。运行检查和生成测试全部随 Go 导出。业务观察者是可信应用代码，验证器适用更窄的可检查子集。
