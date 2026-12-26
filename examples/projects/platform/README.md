# 从一份报价工程构建两个目标

本样品使用 Go 1.27.5 和本机 `be`。在仓库根或解包后的根目录运行。每个输出路径都应空闲。Windows 用 PowerShell 7，Linux 用普通 shell。使用完整程序路径或把它所在的目录放入本次会话的 PATH。

```text
mkdir dispatch
cd dispatch
be init ../examples/projects/platform/project.json
be snapshot ../order.bubble
cd ..
be --human target --snapshot order.bubble --for linux/amd64
be --human target --snapshot order.bubble --for windows/amd64 --build invoice --out ship-windows
be --human target --snapshot order.bubble --for linux/amd64 --build invoice --out ship-linux
```

Windows 上执行 `./ship-windows/app.exe`，应显示 `windows 21 rejected`。Linux 上执行 `./ship-linux/app`，应显示 `linux 15 rejected`。若跨端传输，核对文件 SHA-256 和可信来源，Linux 程序还需执行权限。最后的 rejected 表示负重量被运行契约拦截。

仅在相应目标机上，将 `OS/ARCH` 换成 `windows/amd64` 或 `linux/amd64`，对同一份可信快照运行 `be --human target --snapshot order.bubble --for OS/ARCH --test`。必验两项，含 TestNegativeWeight。普通构建会编译目标测试，但不会运行。省略 `--human` 可读 `surfaces.price.ports.Print.types`，比较两个平台的 Ticket 结构。

把 `dispatch/price/quote_linux.go` 中的单价从 5 改为 6。在 `dispatch` 内 `be publish price`，再 `be adopt price=刚发布的完整引用`，`be snapshot ../next.bubble`。回到上级目录，两次运行 `be --human target --snapshot next.bubble --before order.bubble --for OS/ARCH`。只有 Linux 的目标源码需要重验。Windows 仍会复核 price 的版本。预览不产生通过凭据。
