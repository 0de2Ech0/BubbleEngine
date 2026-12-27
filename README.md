# BubbleEngine

English · [简体中文](README.zh-CN.md) · [![Technical report DOI 10.5281/zenodo.25605980](https://zenodo.org/badge/DOI/10.5281/zenodo.25605980.svg)](https://doi.org/10.5281/zenodo.25605980)

**Let AI make bold changes to your code. Let your project remember what must keep working.**

BubbleEngine (BE) is a local development tool. A component’s callers keep their own contracts and tests for the behavior they rely on. When someone replaces the implementation, BE checks those requirements before the change takes effect.

> **Every test passes. Who spots the test nobody wrote?**

You ask a coding assistant to add shipping quotes for the West region of a shop. It reuses the North implementation. All the existing tests pass, but they only exercise North and South. What happens to the shipping charge when a customer in West gets a refund?

In this example, the shop adopts a [coverage rule](examples/scripts/refunds.json) requiring **a refund test for every quote provider**. The rule stays with the shop when a different developer or assistant takes over. BE flags the missing test for `west.Quote` in the preview and blocks the incomplete change.

[Key capabilities](#key-capabilities) · [Run the refund demo](#run-the-refund-demo) · [Try it with Go alone](#try-it-with-go-alone) · [Open BE with BE & Agent Skill](#open-be-with-be--agent-skill) · [Report and citation](#technical-report-and-citation) · [Roadmap](#roadmap) · [v0.7.0-beta Release](https://github.com/0de2Ech0/BubbleEngine/releases/tag/v0.7.0-beta)

## Key capabilities

The kernel is frozen as of `0.7.0-beta`. BE supports Go natively and exports standalone projects. Our examples use [Protocol 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md) to connect Python, TypeScript and Rust implementations through Go ports.

- **Behavior composition, per-site pinning and consumer-owned contracts.** A **Bubble** is a unit of behavior you can verify, publish and replace independently (written in Go or composed from smaller Bubbles). Exported Go projects ship with generated tests, runtime checks and read-only `*_doc.md`, building and running with no BE runtime.
- **Position-independent packaging (`be:` logical imports).** Move directories or rewire links (`be plan --move` / `--link`) without editing or rehashing unchanged child components. BE projects native Go imports per site and generates read-only `*_doc.md` (switching to `be_docs/` when needed to avoid collisions or embedded resources).
- **Isolated debugging and native microbenchmarks (`be debug` / `//bed:watch` / `--bench`).** Reproduce a single function without expanding the whole project, inject failure stubs, and inspect actual calls and contract rule owners. Draft `//bed:watch` lines are blocked before publication; `be debug --bench` exports zero-trace `b.Loop()` benchmarks for alternating A/B runs via [bench_ab.py](examples/scripts/bench_ab.py). Diagnostics are advisory and never replace verification.
- **Explainable impact, reuse and human–AI tooling.** `be explain` traces changed inputs and capability conflicts back to their owners. Read-only plugins [Atlas](plugins/atlas/) (architecture views and handoff guides), [Clean](plugins/clean/README.md) (shared versions, reuse blockers and test timings) and drafting plugin `Guard` have no adoption authority. The [official Agent Skill](skills/README.md) guides coding assistants inside BE’s contract boundaries.
- **Fixed Go dependencies and cross-language protocols (Protocols 01–03 v1).** Track transitive imports through a single-module fixed `vendor/` tree and export with `-mod=vendor` (conservative pure-Go subset, see [supported scope](engine/docs/checks.md#使用第三方包)). [Protocol 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md) validates Go-owned ports backed by a [Python tariff](examples/scripts/python_rates/README.md) and [Python / TypeScript / Rust batch release checks](examples/scripts/release_batch/README.md) with entry-inventory closure and refusal checks. Each external worker requires its own reviewed runtime.
- **Self-hosted, frozen kernel.** The engine itself is composed of four subsystems (`selection`, `command`, `repository`, `verification`), with `one_decision` enforcing paired `compat` pins across two independent sites. The [compatibility contract](docs/内核冻结与兼容契约.md) locks snapshot format `2`, CLI/receipt/proposal `schema/version: 1` and Protocols `01–03 v1`.

| Who decides? | What that means for the shop |
| --- | --- |
| The implementer publishes a version. | The new version can split pricing and parcel checks into two components behind the same quote interface. |
| The person assembling the shop pins a version at each use site. | North, South and West can share one version. West can then switch versions on its own. |
| The consumer owns the contract. | The shop keeps its refund test even when West replaces its implementation. |
| BE checks the whole proposal. | Submit West and the missing test in one proposal. BE checks the new structure and the verification results before accepting both edits in a single step. |

To catch the same omission when someone adds East, keep the shop’s coverage rule and version choices as well. See [CLI & Collaboration Handbook](docs/命令行与协作手册.md#三be-与-git-的日常协作).

This Atlas view from an earlier run shows which packages a change affects and how they depend on one another. The short references are illustrative.

![Atlas shows affected packages and dependency paths after an engine change](docs/atlas-impact.png)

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

Start with the two-region shipping exercise to try version selection and rollback. You need a full Go SDK, version 1.27.5 or later (the Windows and Linux `amd64` checks use the minimum declared in [engine/go.mod](engine/go.mod)). You can work offline without an account, Python or plugins. Only build and run code you trust.

There are two ways to get `be`:

1. **Download pre-built binaries**: grab the matching `windows-amd64` or `linux-amd64` archive and `BubbleEngine-0.7.0-beta-source.zip` from the [v0.7.0-beta Release](https://github.com/0de2Ech0/BubbleEngine/releases/tag/v0.7.0-beta); or
2. **Build from source**: create an empty sibling directory named `be-try` and run from the source root:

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

Replace `<repo-dir>` with your checkout directory name (for example, `BubbleEngine`). Compare the selected versions and quotes. Try lowering the free shipping threshold from 3000 to 2500 cents in North alone, then add a shop requirement that orders of that size ship free in North and try rolling North back. Use `../be help` to explore the commands.

The [shipping exercise](examples/projects/shipping/) is the single source of truth (no example is embedded inside the `be` binary). After your first attempt, you can [replay the checks](ci/README.md) from the source root.

## Open BE with BE & Agent Skill

The release source archive includes four public snapshots (format `2`) under `roots/` for the engine and its plugins (`engine-0.6.bubble`, `atlas.bubble`, `clean.bubble` and `guard.bubble`). They exclude the private `.bubble/` database, identities and prior verification results.

After extracting the archive, run these commands from the parent of `BubbleEngine-0.7.0-beta/` with `be` and, optionally, `atlas` on your `PATH`. The view and HTML files go outside the new workspace.

```sh
mkdir be-engine-work && cd be-engine-work
be open ../BubbleEngine-0.7.0-beta/roots/engine-0.6.bubble
be --human inspect
# Optional: render a read-only architecture view with Atlas
be view --out ../engine-view.json
atlas ../engine-view.json --checkout . --html ../engine.html
```

**Use BE with a Coding Agent:** load the [official Agent Skill](skills/bubbleengine/SKILL.md) (architect/developer workflows and protocol cheatsheet) so your assistant collaborates inside BE’s contract boundaries.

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

| Topic | Start here |
| --- | --- |
| Unified product handbook & compatibility (Chinese) | [Docs hub](docs/README.md) · [Architecture & model](docs/架构与编程模型.md) · [CLI & collaboration](docs/命令行与协作手册.md) · [Kernel freeze & compatibility](docs/内核冻结与兼容契约.md) |
| Composition, versions and recovery | [Project model](engine/docs/model.md) · [Pinned roots and recovery](engine/docs/rebuild.md) |
| Tests, runtime policies and supported features | [Parcel shop](examples/projects/freight/README.md) · [Contracts and checks](engine/docs/checks.md) |
| Protocols and Agent Skills | [Extension protocols](docs/协议/README.md) · [Conformance suite](ci/README.md) · [Official Agent Skill](skills/README.md) |
| Examples and plugins | [Examples overview](examples/README.md) · [Atlas source](plugins/atlas/) · [Clean plugin](plugins/clean/README.md) · [Atlas verification](ci/README.md#六atlas-多组件样板核验) |
| Hosts and build targets | [Windows and Linux](examples/projects/platform/README.md) |

## Technical report and citation

The [technical report](https://doi.org/10.5281/zenodo.25605980) compares two shop configurations whose exported Go projects matched byte for byte across all 17 files. When we previewed adding West alone, only the shop with the coverage rule flagged the missing refund test. To repeat the comparison, use [BubbleEngine v0.6.0-beta.1](https://github.com/0de2Ech0/BubbleEngine/tree/v0.6.0-beta.1).

[English PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-en.pdf?download=1) · [中文 PDF](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-zh.pdf?download=1) · [Evidence and verification scripts (ZIP)](https://zenodo.org/records/25605980/files/BubbleEngine-TR1-v1.0-evidence.zip?download=1) · [Download BibTeX](https://zenodo.org/records/25605980/export/bibtex)

**Cite the report (APA)**

Xia, T. (2026). *BubbleEngine: Exploring a New Software Engineering Paradigm for the Era of AI-Assisted Programming — Starting with a Missing Refund Test* (Version 1.0). Zenodo. <https://doi.org/10.5281/zenodo.25605980>

## Roadmap

With the `0.7.0-beta` kernel and compatibility boundaries frozen (see the [compatibility contract](docs/内核冻结与兼容契约.md)), the next focus is real-world feedback and open community directions (no fixed release schedule yet):

- **macOS host testing and maintenance.** The maintainer currently has no Mac hardware, so help verifying file locks, exports, crash recovery and builds is very welcome.
- **Multi-language ecosystem and first-class evolution.** Add external adapters and transport bridges under [Protocol 03 v1](docs/协议/03-语言适配器与入口覆盖协议.md) today; informed by real feedback, plan an external Driver protocol for standalone non-Go projects in `v0.8+`.
- **Platform isolation (Protocol 04).** [Protocol 04](docs/协议/04-平台隔离核验接口.md) remains a draft. The public suite covers delegation rules; pre-execution OS sandboxing requires separate platform evidence.
- **Incremental adoption and tooling.** Legacy codebase onboarding, per-site version compatibility checks, domain policy packs, IDE plugins, PR review bots and external automation.

See [Contributing](CONTRIBUTING.md) for core boundaries, non-goals and open contributor tracks. If there’s demand, we’ll also test a third build target, benchmark large checkouts and measure tracing and isolation overhead.

## Reproduce a release

Choose a version on the [Releases page](https://github.com/0de2Ech0/BubbleEngine/releases). For a Git checkout, switch to that release’s tag and compare `git rev-parse HEAD` with the full commit ID in the release notes. The development branch may have moved on.

For a separately attached source ZIP, compare its SHA-256 with the digest next to that filename before extracting it. Pass the filename to `Get-FileHash -Algorithm SHA256` in PowerShell or `sha256sum` on Linux. GitHub packages its automatic source archives separately, so the digest applies only to the named attachment.

## Author, feedback and license

By [Tiange Xia](https://github.com/0de2Ech0) · [Project history, credits and naming](docs/PROJECT.md#english)

If you get stuck, tell us where you first had trouble through [GitHub Issues](https://github.com/0de2Ech0/BubbleEngine/issues), the [voluntary feedback checklist](CONTRIBUTING.md#试用与问题报告) or [xyatyan@gmail.com](mailto:xyatyan@gmail.com). Feedback is voluntary. Please omit private code, personal information and full logs.

[Apache License 2.0](LICENSE) · [NOTICE](NOTICE) · [Third-party notices](THIRD_PARTY_NOTICES.md) · [Contributing](CONTRIBUTING.md)
