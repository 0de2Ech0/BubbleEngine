# 源码、示例和第三方材料

本项目自有的软件、文档和示例适用 [Apache License 2.0](LICENSE)。项目的版权行见 [NOTICE](NOTICE)。如文件或所附材料另有来源和许可声明，请保留适用于该材料的原文。

## 源码中可以找到什么

- [引擎](engine/)、[Atlas](plugins/atlas/)、[Clean](plugins/clean/) 和 [Guard](plugins/guard/) 各有对应的[源码快照](roots/)。快照中也有可恢复的源码、文档、测试及资源。重新导出时请同时核对这些材料的原始声明。
- [双区运费示例](examples/projects/shipping/)与[其他示例](examples/projects/)、[演示脚本](examples/scripts/)包含项目配方、源码、规则、测试和输入数据（`be` 二进制不再内嵌示例模板）。
- Atlas 将[网页模板](plugins/atlas/index.html)、[样式](plugins/atlas/style.css)和[脚本](plugins/atlas/app.js)嵌入工具，生成的页面还包含使用者所选的视图内容。样式引用本机字体。分享页面前，请核对展示内容与可公开范围。

## 可选依赖

[批量版本检查](examples/scripts/release_batch/README.md) 的源码含依赖声明、锁文件和[归档摘要](examples/scripts/release_batch/packages.json)。三个独立的 `semver` 包分别来自 PyPI、npm 和 crates.io。源码包没有附带这些归档或构建出的运行包。准备运行包时请保留各包的原始材料和许可说明。

[离线依赖检查](ci/fixed_vendor.py) 从运行者的 Go SDK 取固定源码以及同目录树下的 LICENSE 和 PATENTS，写入独立测试目录。源码仓不附带 SDK 副本。

## 导出自己的工程

导出目录可能同时包含原样复制的业务源码、测试和数据，以及根据端口和规则生成的接线、检查与测试代码。标为生成的文件也可能保存输入资料的原始字节。请按各部分的实际来源保留适用声明。使用 BE 不会改变使用者对自有输入已有的权利，也不会自动给第三方输入重新授权。

## 构建工具

源码中的演示按需使用另行安装的 Go SDK、Python 与 pip、Node.js 与 npm、Rust 与 Cargo。另行分发构建出的程序、导出工程或网页时，请根据实际包含的运行时、标准库、依赖、资源及输入材料核对相应许可与声明。
