# 限定输出目录的结算单

用 [配方](settle.json) 建一个新工程。`ledger.Total` 负责计算，`command` 是接收目录授权的可信调用端。`reports.WriteReport` 在这次调用传入的目录中独占新建文本文件。用下面的 PowerShell 命令从仓库根目录试验。先让 `be` 和 `go` 可执行。

```powershell
$spec = (Resolve-Path examples/projects/reports/settle.json).Path
New-Item -ItemType Directory -Path settlement | Out-Null
Push-Location settlement
be init $spec
be graph
be export ../statement-go
Pop-Location
Push-Location statement-go
go test -count=1 ./...
$dir = (New-Item -ItemType Directory '结算单').FullName
go run ./cmd/settle $dir 北区-12.txt
Get-Content (Join-Path $dir 北区-12.txt)
go run ./cmd/settle $dir 北区-12.txt
go run ./cmd/settle $dir ../other.txt
Pop-Location
```

第一份报告写入 `parcels=3 total=51 cents` 和换行。后两次应失败。名称只允许字母、数字、连字符、下划线和固定的 `.txt` 后缀。目录必须存在，使用规范绝对路径，目录自身不能是符号链接。调用方选择可信的稳定目录，控制其上级路径，执行期间不允许第三方换掉它。本接口不提供系统沙箱，无法阻止其他进程并发替换目录。

`report/1` 是一个固定实现。往它的包内添加源码、修改签名或重新定义实现都会被拒绝。协作者的 `--limit report` 允许引入该受控接口和纯计算。`read` 是另一项权限。未经证明的系统调用及自行选择目录的普通 Go 入口仍按 `unknown` 报告。读写能力均不授予验证器或第三方插件。
