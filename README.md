# BubbleEngine

English · [简体中文](README.zh-CN.md) · [![Technical report DOI 10.5281/zenodo.25605980](https://zenodo.org/badge/DOI/10.5281/zenodo.25605980.svg)](https://doi.org/10.5281/zenodo.25605980)

**Exploring a new software engineering paradigm for AI-assisted programming**

BubbleEngine (BE) is a local development tool. Compose code around behaviors, pin versions at individual use sites and let consumers keep their own acceptance criteria. Go is currently the native first-class language with standalone exports; [Protocol 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md) also demonstrates Go-owned ports backed by external Python, TypeScript and Rust workers.

> **Every test passes. Who spots the test nobody wrote?**

You ask a coding assistant to add shipping quotes for the West region of a shop. It reuses the North implementation. All the existing tests pass, but they only exercise North and South. What happens to the shipping charge when a customer in West gets a refund?

In this example, the shop adopts a [coverage rule](examples/scripts/refunds.json) requiring **a refund test for every quote provider**. The rule stays with the shop when a different developer or assistant takes over. BE flags the missing test for `west.Quote` in the preview and blocks the incomplete change.

[Run the refund demo](#run-the-refund-demo) · [Try it with Go alone](#try-it-with-go-alone) · [Design](engine/docs/model.md) · [Report and citation](#technical-report-and-citation) · [Roadmap](#roadmap) · [Releases](https://github.com/0de2Ech0/BubbleEngine/releases)

## One implementation, three regions. Who decides what changes?

A **Bubble** is a unit of behavior you can verify, publish and replace independently. A Bubble can contain Go code or connect smaller Bubbles.

| Who decides? | What that means for the shop |
| --- | --- |
| The implementer publishes a version. | The new version can split pricing and parcel checks into two components behind the same quote interface. |
| The person assembling the shop pins a version at each use site. | North, South and West can share one version. West can then switch versions on its own. |
| The consumer owns the contract. | The shop keeps its refund test even when West replaces its implementation. |
| BE checks the whole proposal. | Submit West and the missing test in one proposal. BE checks the new structure and the verification results before accepting both edits in a single step. |

The exported Go project includes generated tests, runtime checks and generated `*_doc.md` contract docs. It builds and runs without a BE runtime. To catch the same omission when someone adds East, keep the shop’s coverage rule and version choices as well. See [CLI & Collaboration Handbook](docs/命令行与协作手册.md#三be-与-git-的日常协作).

## Run the refund demo

Start in the root of a trusted checkout. You need a full Go SDK and Python 3.10+ (`python3` on some Linux systems). Choose an output directory that does not exist yet. Builds and checks run project code with your local permissions.

```sh
python examples/scripts/demo.py shop ../be-shop
```

The script builds the tools locally and walks through one rejected change and one successful adoption. Some messages and the linked guides are in Chinese. Follow the files in `../be-shop/` in this order.

| File | What to look for |
| --- | --- |
| `gap.html` | In Atlas, trace `west.Quote` to the shop’s [refund requirement](examples/scripts/refunds.json). |
| `gap.guide.md`, `after.guide.md` | Follow the [position guide](docs/协议/01-视图与观测回执协议.md#五atlas-只读消费契约) from the missing test to the owner, proposal, verification receipt and exported test. |
| `denied.json` | BE rejects the proposal to add West alone. The script checks that no West directory appeared and the history stayed unchanged. |
| `joint.json` | Guard drafts a second proposal using the North case. Compare the two edits and find the owner of the new test. |
| `after.html` | Inspect the accepted change. Atlas displays the result and Guard drafts edits. Neither tool can approve a change. |

The script removes its local copies of both plugins and forces a fresh check. It exports the project to `native/`, then tests and runs it with Go. See `result.json` for the summary. The original order program still asks only North and South for quotes.

```text
350 g / north 535 / south 935
```

The new refund test calls West. The [step-by-step quickstart](docs/快速上手.md) shows how a preview differs from a confirmed change.

## Try it with Go alone

Start with the two-region shipping exercise to try version selection and rollback. You need the source and a full Go SDK, version 1.27.5 or later. The Windows and Linux (amd64) checks use the minimum version declared in [engine/go.mod](engine/go.mod). You can work offline without an account, Python or plugins. Only build and run code you trust.

Create an empty directory named `be-try` beside the source directory. If it already exists, choose a fresh name and adjust the paths below. Run these commands from the source root.

```text
go version
go -C engine build -trimpath -buildvcs=false -mod=readonly -o ../../be-try/ ./cmd/be
```

**Windows · PowerShell 7**

```powershell
Set-Location -LiteralPath ../be-try
./be.exe --human version
```

**Linux · Shell**

```sh
cd ../be-try
./be --human version
```

Check the BE version, host platform, Go version and snapshot format. Stay in `be-try`. To start the [shipping exercise](docs/快速上手.md#第一部分第一次用-be只用-go双区运费练习), run the following commands. On Windows, use `./be.exe` and `../be.exe` if needed.

```text
mkdir shop
cd shop
../be --human init ../../<repo-dir>/examples/projects/shipping/bubble.json
../be --human test
../be --human inspect north
../be --human inspect south
go run ./cmd/shop 2700
```

Replace `<repo-dir>` with your checkout directory name (for example, `BubbleEngine`). Compare the selected versions and quotes. Try lowering the free shipping threshold from 3000 to 2500 cents in North alone. Can you keep South’s shipping charge at 900 cents on a 2700-cent order? Then add a shop requirement that orders of that size ship free in North. What happens when you try to roll North back? Use `../be help` to explore the commands.

The [shipping exercise](examples/projects/shipping/) is the single source of truth (no example is embedded inside the `be` binary). After your first attempt, you can [replay the checks](ci/README.md) from the source root.

## Explore further

Return to the source root. The demos below require Python 3.10+ and a full Go SDK. Give each a new output path.

```sh
python examples/scripts/demo.py rates ../be-rates
python examples/scripts/demo.py engine ../be-engine
python -B -X utf8 examples/scripts/exchange.py ../be-transfer
```

- **Same version, different policies.** In the [rates example](examples/projects/rates/README.md), two sites share one implementation. When the service is busy, look for the site that retries and the one that returns a partial result immediately.
- **BE changes itself.** Compare the predicted impact in `../be-engine/impact.html` with the results in `verified.html`. The script replaces the engine’s evidence retention policy, then uses the new engine to roll back. Expect several full builds.
- **Transfer work offline.** The [offline exchange exercise](docs/命令行与协作手册.md#四离线归档与增量交换) compares a full private restore against three deliveries. Follow an unused release, a rollback with zero new objects, a fork and a return trip. The receiver makes its own adoption decision. Run this exercise only with synthetic data.

This Atlas view from an earlier run shows which packages a change affects and how they depend on one another. The short references are illustrative.

![Atlas shows affected packages and dependency paths after an engine change](docs/atlas-impact.png)

| Topic | Start here |
| --- | --- |
| Unified product handbook (Chinese) | [Docs hub](docs/README.md) · [Architecture & model](docs/架构与编程模型.md) · [CLI & collaboration](docs/命令行与协作手册.md) |
| Composition, versions and recovery | [Project model](engine/docs/model.md) · [Pinned roots and recovery](engine/docs/rebuild.md) |
| Tests, runtime policies and supported features | [Parcel shop](examples/projects/freight/README.md) · [Contracts and checks](engine/docs/checks.md) |
| Drafts, permissions, protocols and Agent Skills | [Extension protocols](docs/协议/README.md) · [Conformance suite](ci/README.md) · [Official Agent Skill](skills/README.md) |
| Examples and multi-component plugin | [Examples overview](examples/README.md) · [Atlas source](plugins/atlas/) · [Atlas verification](ci/README.md#六atlas-多组件样板核验) |
| Hosts and build targets | [Windows and Linux](examples/projects/platform/README.md) |

## Technical report and citation

The [technical report](https://doi.org/10.5281/zenodo.25605980) compares two shop configurations whose exported Go projects matched byte for byte across all 17 files. When we previewed adding West alone, only the shop with the coverage rule flagged the missing refund test. To repeat the comparison, use [BubbleEngine v0.6.0-beta.1](https://github.com/0de2Ech0/BubbleEngine/tree/v0.6.0-beta.1).

[English PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-en.pdf?download=1) · [中文 PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-zh.pdf?download=1) · [Evidence and verification scripts (ZIP)](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-evidence.zip?download=1) · [Download BibTeX](https://zenodo.org/records/25605980/export/bibtex)

**Cite the report (APA)**

Xia, T. (2026). *BubbleEngine: Exploring a New Software Engineering Paradigm for the Era of AI-Assisted Programming — Starting with a Missing Refund Test* (Version 1.0). Zenodo. <https://doi.org/10.5281/zenodo.25605980>

## Roadmap

**Easier handoffs come first.** In 0.7.0-beta, [Atlas can prepare an optional guide](docs/协议/01-视图与观测回执协议.md#五atlas-只读消费契约) for `west.Quote`. Compare `gap.guide.md` and `after.guide.md` from the refund demo. Who owns the rule? What did the adoption receipt actually verify? We're testing when the guide helps readers find the answer.

**In the 0.7.0-beta source tree**

- **Position-independent Go packages.** [Preview a move in the engine](engine/docs/cli.md#移动已有组件) with `be plan --move boundary=internal/types --out ../move.json`. A packed component keeps its immutable reference when its parent changes the directory or wiring. BE projects imports for each site and checks test evidence against the actual Go inputs.

- **Generated documentation.** Each site gets a read-only `*_doc.md`. The root summarizes rules, probes and verifiers. Go uses `be_docs/` to avoid duplicate names and embedded resources. In an older workspace, [preview missing documents](engine/docs/rebuild.md#补齐生成文档) with `be repair-docs --preview`.
- **Composed engine, consolidated layout & Atlas 4-Bubble plugin.** The engine itself is composed into four subsystems (`selection`, `command`, `repository`, `verification`) with `one_decision` enforcing paired `compat` pins across two independent use sites (`selection/compat` and `command/compat`). Static projects and runnable scripts live under [examples/](examples/README.md); CI and conformance live under [ci/](ci/README.md); [plugins/atlas](plugins/atlas/) separates `entry`, `analysis`, `scan`, and `quality`.
- **[Compatibility](docs/内核冻结与兼容契约.md).** Snapshot format 2, CLI receipts and edit proposals v1, and the v1 contracts in [protocols 01–03](docs/协议/README.md) define the stable boundaries. See the [conformance suite](ci/README.md) and the [Agent Skill](skills/README.md).
- **[Fixed Go dependencies](engine/docs/checks.md#使用第三方包).** Supply a single module and its verified vendor tree. The graph follows imports through third-party packages and records which test inputs changed. Dependency resolution stays with Go.
- **[Benchmark a draft](engine/docs/cli.md#导出原生微基准).** Export a native Go benchmark with scalar inputs and fixed replies. [Compare implementations](examples/scripts/bench_ab.py) in alternating pairs, then check the real consumers without stubs.
- **[Language adapters](docs/协议/03-语言适配器与入口覆盖协议.md).** Go owns the port and checks. Try a [Python tariff](examples/scripts/python_rates/README.md) or [batch release checks in Python, TypeScript and Rust](examples/scripts/release_batch/README.md). Each external worker needs its own reviewed runtime.

- **[Clean](plugins/clean/README.md).** See which consumers share a version, which static dependencies prevent test reuse and where an actual run spent time. This optional plugin reads BE views, detached source and test receipts. It shares the pinned source measurements used by Atlas and has no admission authority.
- **[Explain a rerun](engine/docs/cli.md#为什么需要重跑) and [debug one call](engine/docs/cli.md#隔离调试).** `be explain` follows changed inputs and capability requirements back to their owners. To see why a partial rate of 7 becomes 17, use `be debug` with an expired-cache stub. Compare actual calls and contract phases, add a scalar `//bed:watch` in a draft or keep a standalone Go project. Only use `--run` with trusted code. Debug traces never count as verification evidence.

We’re also exploring these questions. There’s no release schedule yet.

- **More languages.** Which projections and entry guarantees can be supported for other hosts and language toolchains?
- **Compatibility.** Which versions meet each consumer’s requirements? Compare them by use site, explain failures and distinguish a failed check from a blocked check or missing evidence.
- **Contract guarantees.** Can consumers specify when they need tests, static analysis, checks on every call or enforcement by the execution environment? Trace which restrictions nested components inherit and which operations a caller may delegate.
- **Architecture changes.** Distinguish type references from calls, renames from replacements or moves, and existing violations from new or recurring ones.
- **Verification and reuse.** Compare incremental checks with full reruns. In projects that share one implementation across many sites, measure how much work it takes to change, verify and roll back a version.
- **Platform isolation.** [Protocol 04](docs/协议/04-平台隔离核验接口.md) remains a draft. The public suite exercises delegation rules. Enforcing restrictions before execution requires separate platform evidence.
- **Community directions.** See [Contributing](CONTRIBUTING.md) for core boundaries, non-goals and areas open to community contributors, including macOS host testing and maintenance, incremental adoption for legacy codebases, additional language adapters, policy packs, platform sandboxes, IDE plugins and external automation tools.

If there’s demand, we’ll also test a third build target, benchmark large checkouts and measure the overhead of tracing calls and isolating components.

## Reproduce a release

Choose a version on the [Releases page](https://github.com/0de2Ech0/BubbleEngine/releases). For a Git checkout, switch to that release’s tag and compare `git rev-parse HEAD` with the full commit ID in the release notes. The development branch may have moved on.

For a separately attached source ZIP, compare its SHA-256 with the digest next to that filename before extracting it. Pass the filename to `Get-FileHash -Algorithm SHA256` in PowerShell or `sha256sum` on Linux. GitHub packages its automatic source archives separately, so the digest applies only to the named attachment.

## Author, feedback and license

By [Tiange Xia](https://github.com/0de2Ech0) · [Project history, credits and naming](docs/PROJECT.md#english)

If you get stuck, tell us where you first had trouble through [GitHub Issues](https://github.com/0de2Ech0/BubbleEngine/issues), the [voluntary feedback checklist](CONTRIBUTING.md#试用与问题报告) or [xyatyan@gmail.com](mailto:xyatyan@gmail.com). Feedback is voluntary. Please omit private code, personal information and full logs.

[Apache License 2.0](LICENSE) · [NOTICE](NOTICE) · [Third-party notices](THIRD_PARTY_NOTICES.md) · [Contributing](CONTRIBUTING.md)
