# BubbleEngine 0.7.0-dev · 引擎源码

BubbleEngine（BE）把组件的端口、接线、版本和测试责任保存在一起。构建和验证会在本机执行代码。请只打开可信项目，准备完整的 Go SDK、可写的临时目录与构建缓存。

[开始查阅](docs/first.md) · [模型导航](docs/model.md) · [契约与支持范围](docs/checks.md) · [命令与协作](docs/cli.md) · [恢复与自举](docs/rebuild.md) · [贡献说明](CONTRIBUTING.md)

## 从原生源码构建

引擎要求完整的 Go 1.27.5 或更高版本 SDK。Windows 和 Linux amd64 的检查使用 [go.mod](go.mod) 声明的最低版本 Go 1.27.5。从该文件所在目录执行。先在同级准备一个新的空目录 `try`。若要做双区运费练习，请直接按完整源码根目录的 README 构建一次。

```text
go version
go build -trimpath -buildvcs=false -mod=readonly -o ../try/ ./cmd/be
```

进入 `try`。Windows 用 `./be.exe --human version`，Linux 用 `./be --human version`。核对平台、快照格式与程序摘要。用 `./be help` 查看命令。需要机器可读的回执时，去掉 `--human` 选项。

## 从哪个文件开始读

- `cmd/be` 负责命令行。`internal` 下的组件分别处理模型、导出、验证和存储。可从[源码导航](docs/model.md)追踪一个真实的兼容性决定。
- [双区运费模板](internal/shiptemplate/README.md)由 `shiptemplate` 独立持有。当前根的接线决定下一次构建中 `be example` 展开的内容。
- 在引擎模块目录用 `go build ./...` 和 `go test -count=1 ./...` 复验源码，无需 BE 工作库或插件。
- 要在 BE 中继续开发引擎本身，请在另一个新目录按[恢复步骤](docs/rebuild.md)打开对应快照。导出的原生目录可以独立构建，本机历史、身份和未发布草稿另行保存。
