# 双区运费模板

本位置 `shiptemplate` 提供 `Files` 端口。引擎根将 `entry.ShippingFiles` 接到这里。所有可编辑输入都在 [sample](sample/) 中。Go 文件和模块声明使用 `.src` 打包，命令展开时去掉后缀。测试和配方跟随同一个引用。

在引擎模型工作库里改手写输入，执行 `be test --draft shiptemplate`、`be publish shiptemplate --preview`，检查后再发布。用返回的完整引用预览并采用，重新导出、构建引擎。只发布不会改变当前选版。已构建的二进制也不会自动跟随选版改变。

从新构建的程序执行 `be example sample`，进入一个新的空目录运行 `be init ../sample/bubble.json`。命令会验证并写出一个有独立历史的双区商店。使用 [composite.json](sample/composite.json) 可为一个位置试用组合版。保留旧完整引用，回退时仍需通过商店要求。

完整源码仓里的 `samples/shipping/` 仅供阅读。用上述程序向尚不存在的目录展开后逐项核对并同步这份派生目录，最后从仓库根执行 `go test -count=1 -v examples/first_test.go`。
