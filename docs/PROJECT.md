# BubbleEngine

[English](#english) · [简体中文](#简体中文) · [README](../README.md) · [中文首页](../README.zh-CN.md)

## English

### History

The first idea for BubbleEngine was an editor that would show developers which components used the code they were reading and which version each had selected.

- **May to July 2026.** A design document dated May proposed recording connections and versions as project data. In June, work shifted to a Go engine and command-line tools. By July, the design called for recipients to build exported source with Go alone, without the author's BE database.
- **September 2026.** A prototype test selected two versions of one component at different use sites in the same Go project.
- **December 2026.** During the rewrite, the earlier tool managed the new kernel's Go source. The new engine then took over those files and organized them by responsibility. The old database was archived. Version 0.4 unified function blocks and modules as Bubbles. A Bubble can be implemented in Go or composed of other Bubbles. BE records ports, connections and version choices. Go code determines the order of calls.

**The caller and the component that holds a requirement can differ.** A layout component might call a paginator while the report component requires a sample to fit exactly two pages. The report keeps that requirement even if the paginator changes.

These dates come from design and development records. They do not establish the date of first public availability.

### Credits

Tiange Xia ([@0de2Ech0](https://github.com/0de2Ech0)) initiated BubbleEngine and designed its original architecture.

Developers rewrote the Go engine and command-line tools and built Atlas, Guard, examples and tests. They turned counterexamples from a user's review into regression tests for 0.5 and tested local builds of 0.6 on Windows and Linux. Reviewers checked the source archive against the files and independently rebuilt the trial package on Windows.

**Use of AI tools.** Codex wrote and tested part of the earlier prototype's Windows recovery code. Gemini reviewed the implementation, ran selected tests and checked developer test records. Two local AI reviews of 0.4 examined the user workflow and the rules for accepting version changes. AI tools also helped revise early designs, draft documentation, compare source files and write verification scripts.

For credit corrections, follow the [contribution guide](../CONTRIBUTING.md) and identify the file or version. Citation is voluntary. If you cite the software, include its name and the version you used. See [NOTICE](../NOTICE) and the [third-party notices](../THIRD_PARTY_NOTICES.md) for attributions.

During development toward 0.7, Codex also implemented and tested the first-use exercise, Atlas guides and offline transfers. Gemini Neon reviewed Atlas and offline transfer code and answered [handoff questions](交接对照.md) about the engine and sample projects. These sessions were read-only.

### Prior work

- [Jiazzi (2001), §2.3, Figs. 7–8](https://prolangs.cs.vt.edu/refs/docs/McDirmid-oopsla01.pdf#page=4) shows how multiple instances of the same unit can be wired differently.
- [Built-in Contract Testing in Component-based Application Engineering (2002), §3.1](https://cliplab.org/~clip/Conferences/Colognet/ITCLS-2002/PAPERS/HansGross.pdf#page=6) discusses how a client can test a provider before establishing a connection.

### Project name

BubbleEngine is abbreviated as BE. Its components are called Bubbles, its command is `be`, and its accompanying tools include Atlas and Guard.

When describing provenance or compatibility, name the tools and versions you used. For example, “This project uses BubbleEngine to export Go source.” If you maintain an independent project, identify its maintainers and avoid implying official endorsement, operation or support.

See [section 6 of the Apache License 2.0](../LICENSE) for terms on names and trademarks. BubbleEngine does not require promotional text in your user interface.

## 简体中文

### 项目简史

BubbleEngine 最初的设想是一款编辑器。开发者读到一段代码时，就能看清哪些组件在用它，各自选了哪一版。

- **2026 年 5 月至 7 月。** 一份封面日期为 5 月的设计稿把组件间的连接和版本列为需要保存的工程信息。6 月，项目决定先做 Go 引擎和命令行工具。7 月，项目提出让接收者直接用 Go 构建导出的源码，无需作者的 BE 本地数据库。
- **2026 年 9 月。** 旧原型已有一项测试，让同一组件在一个 Go 工程的两个位置分别使用不同版本。
- **2026 年 12 月。** 重写时，旧工具先管理新内核的 Go 源码，再把源码交给新引擎按职责重新组织。旧数据库留作档案。0.4 把原先的功能块和模块统一成 Bubble。一个 Bubble 可以直接用 Go 实现，也可以由几个子组件连接而成。BE 记录端口、连接和版本选择，Go 代码决定调用顺序。

**调用方与要求持有者可以不同。** 排版组件调用分页组件，报表组件要求某份样稿恰好排成两页。即使换了分页组件，这项要求仍由报表组件持有。

上述日期来自设计与开发记录，不能据此确定项目首次公开的日期。

### 贡献与署名

Tiange Xia ([@0de2Ech0](https://github.com/0de2Ech0)) 发起了 BubbleEngine 项目并完成原始设计。

开发者重写了 Go 引擎和命令行工具，开发了 Atlas、Guard、示例与测试。他们把用户审阅时提出的反例纳入 0.5 回归测试，并在 Windows 和 Linux 上从源码构建和测试了 0.6 的本地版本。复核者核对了源码与归档的对应关系，并在 Windows 上独立重建了试用样品。

**AI 工具参与的工作。** Codex 编写并测试了旧原型的部分 Windows 故障恢复代码。Gemini 审阅了实现，运行了部分定向测试，并复核了开发验证记录。0.4 的两次本地 AI 复核分别检查了使用流程和版本准入规则。AI 工具还参与了早期设计文稿修订、项目说明起草、源码比对和复验脚本编写。

如需更正署名，请按[参与说明](../CONTRIBUTING.md)指出相关文件或版本。引用软件完全自愿，建议写明项目名和所用版本。材料来源及随附声明见 [NOTICE](../NOTICE) 与[第三方说明](../THIRD_PARTY_NOTICES.md)。

在面向 0.7 的开发中，Codex 还参与实现和测试了入门练习、Atlas 指南和离线交换。Gemini Neon 在只读条件下审阅了 Atlas 和离线交换代码，并回答了与引擎和示例有关的[交接问题](交接对照.md)。

### 技术先例

- [Jiazzi (2001), §2.3, Figs. 7–8](https://prolangs.cs.vt.edu/refs/docs/McDirmid-oopsla01.pdf#page=4) 说明同一单元的多个实例可以分别接线。
- [Built-in Contract Testing in Component-based Application Engineering (2002), §3.1](https://cliplab.org/~clip/Conferences/Colognet/ITCLS-2002/PAPERS/HansGross.pdf#page=6) 讨论客户组件如何在建立连接前测试提供方。

### 项目名称

BubbleEngine 简称 BE，组件称 Bubble，命令为 `be`。Atlas 与 Guard 是随源码一同提供的工具。

描述来源和兼容性时，可按实际情况写明所用工具及版本，例如“本项目使用 BubbleEngine 导出 Go 工程”。独立开发或维护的项目请标明自己的维护方，避免造成官方认可、运营或支持的误解。

有关项目名称、商标和来源描述的许可边界，见 [Apache License 2.0 第 6 条](../LICENSE)。项目不要求在使用者界面展示宣传文字。
