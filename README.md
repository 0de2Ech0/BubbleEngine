一笔订单的运费由哪段代码算出？如果只改一个地区的规则，怎样查清改动会影响谁？BubbleEngine（BE）让你查看组件（Bubble）之间的连接，在每个使用位置选择版本，并导出能独立构建和测试的 Go 工程。Tiange Xia ([@0de2Ech0](https://github.com/0de2Ech0)) 发起了 BubbleEngine 项目并完成原始设计。参见[项目简史](HISTORY.md)与[贡献记录](AUTHORS.md)。

Which code calculates the shipping fee for an order? If you change the rules for one region, how can you tell who is affected? BubbleEngine (BE) lets you trace connections between components (Bubbles), choose a version at each use site, and export Go source you can build and test independently. Tiange Xia ([@0de2Ech0](https://github.com/0de2Ech0)) initiated BubbleEngine and designed its original architecture. See the [project history](HISTORY.md) and [contributor credits](AUTHORS.md).

## 取得源码

选用同一版本的任一入口。请先从可信来源核对版本与来源，再在一个新目录开始。

- **Git**　从 [BubbleEngine](https://github.com/0de2Ech0/BubbleEngine) 克隆项目，签出 `v0.6.0-beta.1`，用 `git rev-parse HEAD` 对照[发行记录](https://github.com/0de2Ech0/BubbleEngine/releases/tag/v0.6.0-beta.1)中的完整提交号。
- **手工源码附件**　下载该版本的 `bubbleengine-0.6.0-beta.1-source.zip`。在下载目录用 PowerShell 的 `Get-FileHash -Algorithm SHA256 ./bubbleengine-0.6.0-beta.1-source.zip` 或 Linux 的 `sha256sum bubbleengine-0.6.0-beta.1-source.zip` 与发行记录中的 SHA-256 比对，一致后再解包。页面自动生成的源码包有自己的压缩格式，不能套用这个摘要。

本版提供源码。BE 和 Atlas 为 `0.6.0-beta.1`，随附的 Guard 保留组件版本 `0.5.0`。一次操作面向一个受支持的本地 Go 模块，范围见[支持表](engine/docs/checks.md)。本机历史、身份与未发布草稿请另行备份。

## 第一次运行只需要 Go

构建与验证会在你的本机权限下执行项目代码。**只用可信源码和完整的 Go SDK。** 这里使用官方 Go 1.27.5，验证平台为 Windows 和 Linux amd64。九个本地模块声明 `go 1.22.1`，`example.org` 路径是本地模块标识。拿到源码后，首次练习无需 Python、插件、Git、网络或账号。

在含本文件的源码根目录打开终端。先在它的同级**新建一个空目录** `be-try`。如该名字已存在，另选新名字并同步替换下文的 `be-try`。回到源码根目录执行下列两行。

```text
go version
go -C engine build -trimpath -buildvcs=false -mod=readonly -o ../../be-try/ ./cmd/be
```

`-C engine` 让 Go 在引擎模块中构建。第二行直接把程序放进刚才的练习目录。成功时可能没有输出。按终端选择一组命令。

**Windows · PowerShell 7**

```powershell
Set-Location -LiteralPath ../be-try
./be.exe --human version
```

**Linux · shell**

```sh
cd ../be-try
./be --human version
```

确认显示 BubbleEngine `0.6.0-beta.1`、宿主平台、Go 版本和快照格式 2。**留在 `be-try`，打开[双区运费任务单](docs/试用.md)。** 先独立尝试。完成或决定停下后，可向主持人索取同一版的参考过程。[反馈](docs/反馈.md)完全自愿。

## 另选的三个演示

练习结束后，回到含本文件的源码目录。下面的脚本另需 Python 3.10+ 标准库，在 Linux 上可把 `python` 换成 `python3`。每行独立执行，使用不同且尚不存在的输出目录。脚本从源码构建所需的本地工具，并保存 `result.json`。

```text
python examples/demo.py rates ../be-rates
python examples/demo.py engine ../be-engine
python examples/demo.py shop ../be-shop
```

- **报价柜台**　观察最低报价要求如何阻止漏挂。修复后只换一处的费率，再恢复，最后在 `../be-rates/delivery` 内运行 `go test -count=1 ./...` 与 `go run ./cmd/shop`。
- **引擎自己换版**　更换 `verify` 的证据保留实现，比较 `../be-engine/impact.html` 的预估与 `verified.html` 的实跑。脚本用换版后的程序回退，核对快照、原生文件和程序字节，期间会完整重编并验证多次。
- **开设新渠道**　查看 Atlas 找到的退款案例缺口和 Guard 的变更提案，移走插件后再验证。详见[演示步骤](docs/演示.md)。

下图来自早期演示，展示如何沿依赖路径查找受影响的包。图中的短引用仅作示意，本次引用请看自己生成的页面。

![Atlas 显示引擎换版前后的选择和受影响的包](docs/atlas-impact.png)

## 按问题查阅

| 问题 | 在哪里找 |
| --- | --- |
| 同一计费实现如何分别处理重试和部分结果 | [费率样例](samples/rates/README.md) · [契约与支持范围](engine/docs/checks.md) |
| 怎样使用结构体、多参数、多返回值和观察函数 | [包裹与订单](samples/freight/README.md) |
| 同一份实现怎样构建并验证两个目标 | [Windows 与 Linux](samples/platform/README.md) |
| 引擎如何组织自己的实现，怎样恢复 | [模型与实现](engine/docs/model.md) · [固定根与恢复](engine/docs/rebuild.md) |
| 如何保留草稿、审阅变化和处理冲突 | [命令与受管协作](engine/docs/cli.md) · [Git 协作](docs/Git协作.md) |
| 怎样读架构图和审阅批量编辑 | [Atlas 与 Guard](docs/工具协议.md) |

## 反馈与许可

试用反馈完全自愿。可以使用[反馈表](docs/反馈.md)，也可以只说第一次卡在哪里。公开问题请到 [GitHub Issues](https://github.com/0de2Ech0/BubbleEngine/issues)，项目联络可写信给 [xyatyan@gmail.com](mailto:xyatyan@gmail.com)。请勿发送私有工程、个人信息或完整日志。

本项目自有软件按 [Apache License 2.0](LICENSE) 提供。另见 [NOTICE](NOTICE)、[材料与第三方声明](THIRD_PARTY_NOTICES.md)、[项目名称](TRADEMARK.md)和[参与说明](CONTRIBUTING.md)。核对手工源码附件时，请使用对应版本发行页列出的文件名和 SHA-256。
