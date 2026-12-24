# BubbleEngine 简史 · A short history of BubbleEngine

Tiange Xia ([@0de2Ech0](https://github.com/0de2Ech0)) 发起了 BubbleEngine 项目并完成原始设计。最初的设想是做一款编辑器，让开发者在读代码时就能看清哪些组件在用它，各自选了哪一版。

## 从编辑器到 Go 工程

一份封面日期为 2026 年 5 月的设计稿把组件间的连接和版本列为需要保存的工程信息。6 月，项目决定先做 Go 引擎和命令行工具。7 月，项目提出让接收者直接用 Go 构建导出的源码，无需 BE 的本地数据库。9 月的旧原型已有一项测试，让同一组件在一个 Go 工程的两个位置分别使用不同版本。

12 月重写时，旧工具先管理新内核的 Go 源码，再把源码交给新引擎按职责重新组织。旧数据库留作档案。0.4 把原先的功能块和模块统一成 Bubble。一个 Bubble 可以直接用 Go 实现，也可以由几个子组件连接而成。BE 记录端口、连接和版本选择，Go 代码决定调用顺序。

**调用方与要求持有者可以不同。** 设想一个报表工程。排版组件调用分页组件，报表组件则规定某份样稿应恰好排成两页。这里，排版组件发起调用，报表组件持有页数要求。

## From an editor to a Go project

Tiange Xia ([@0de2Ech0](https://github.com/0de2Ech0)) initiated BubbleEngine and designed its original architecture. The project began with an idea for an editor that would show developers which components used the code they were reading and which version each had selected.

A design document with a May 2026 cover date called for saving component connections and versions as part of the project. In June, the project focused on a Go engine and command-line tools. By July, the design called for recipients to be able to build exported source with Go without access to BE’s local database. The September prototype included a test that selected two versions of one component at different use sites in a single Go project.

During the December rewrite, the earlier tool managed the new kernel’s Go source. The new engine took over those files and reorganized them by responsibility. The old database was kept as an archive. Version 0.4 unified function blocks and modules as Bubbles. A Bubble can be implemented directly in Go or composed of other Bubbles. BE records ports, connections and version choices. Go code determines the order of calls.

**The caller and the component that holds a requirement can differ.** Imagine a reporting project in which a layout component calls a paginator. The report component specifies that a sample must span exactly two pages. The layout component makes the call. The report component holds the page-count requirement.

## 技术先例 · Prior work

- [Jiazzi (2001), §2.3, Figs. 7–8](https://prolangs.cs.vt.edu/refs/docs/McDirmid-oopsla01.pdf#page=4) 说明同一单元的多个实例可以分别接线。Multiple instances of one unit can be wired differently.
- [Built-in Contract Testing in Component-based Application Engineering (2002), §3.1](https://cliplab.org/~clip/Conferences/Colognet/ITCLS-2002/PAPERS/HansGross.pdf#page=6) 讨论客户组件如何在建立连接前测试提供方。A client component can test a provider before establishing the connection.

文中的项目日期来自设计与开发记录。首次公开日期尚未核实。Project dates refer to design and development records. The date of first public availability has not been verified.

[项目首页 · README](README.md) · [贡献与署名 · Credits](AUTHORS.md)
