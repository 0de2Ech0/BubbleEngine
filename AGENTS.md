# Working on BubbleEngine

BubbleEngine (BE) lets people and coding assistants change one use site while keeping the consumer's requirements enforceable across versions. If a new site lacks a required test, which rule will catch the omission?

## Understand the change

Read the [refund example and project goals](README.md) and the [architecture map](engine/docs/model.md) on first contact. Follow the affected command through the implementation to the component that makes the decision. Check the [supported contracts](engine/docs/checks.md) when changing a boundary. Distinguish current behavior from roadmap items.

Before changing behavior, identify the requirement owner, the selected version at each affected site, the callers, and one counterexample that would expose a bad change. Use `be inspect`, `be graph` or a small reproduction to resolve uncertainty. Revisit only the relevant boundaries for follow-up edits.

## Design around ownership

- Keep a Bubble's identity, its immutable version, its use sites and the exported files distinct. Check sibling selections and ancestor requirements when changing one site.
- For a packed Go component, edit ordinary native imports. Use a [placement proposal](engine/docs/cli.md#移动已有组件) to change a directory or wire. Compare child references and `sources` for stored identity, `files` for checkout bytes and the package graph for actual test inputs. Recheck consumers and capability bounds even if every child pin is unchanged.
- Look for an existing port, component, validator or fixture first. For example, model selection and validator replacement pin the same `compat` version at `selection/compat` and `command/compat`. Edit one occurrence, publish it and preview both selections together. The root checks both wires and pins. Reuse behavior that should evolve together. Express local differences through wiring, selection or policy. Introduce a Bubble when it needs independent selection, replacement or verification. Keep local helpers with their owner.
- Keep each decision in one place. The CLI gathers intent. Plugins may analyze, display and draft. BE checks the complete candidate and applies selections through `Repo.Apply`. Preserve capability limits and independent review. Keep filesystem and process effects explicit, including transitive dependencies.
- Keep protocols out of `internal/repository/store`. Before adding a storage primitive, identify which reads need one lock and which writes must become visible together. Test refusals before commit and interruptions on both sides of the commit point. Keep cross-repository synchronization, automatic fork merging and contributor accounting outside the storage kernel.
- Follow the [offline transfer example](engine/docs/model.md#离线交付的三个边界). Keep deterministic decisions in `internal/repository/provenance` and I/O and orchestration in `internal/repository/transfer`. Use `Repo.ReadConsistent` for a locked read. `Repo.CommitDelivery` registers immutable objects and a receipt without changing the selection, checkout or authority.
- Keep exported programs buildable, testable and runnable with native tools, without a BE installation, a project database or plugins.

## Choose contracts by risk

Prefer native BE contracts for obligations that must survive replacement. Use the phases that apply. Cover state, concurrency and business conditions outside the supported contract model with explicit code and tests.

| Concern | What to check |
| --- | --- |
| Runtime | A `before` rejection calls the target zero times. An `after` rejection preserves the actual result with the contract error. For `on_failure`, check the original cause, partial results and permitted responses. |
| Retry and recovery | Bound retries to one layer. Require repeat-safe behavior and inputs free of mutable references. Check recovered and default values against result constraints. Business writes do not roll back automatically. |
| Test ownership | Providers test internal invariants. Consumers keep acceptance tests across upgrades. For `selection/model.Readable`, the model checks the current format and the engine root checks that a future format is unsupported. |
| Architecture | Encode durable coverage and dependency rules at their owner. A new quote provider must satisfy the shop's refund rule. Keep compatibility checks independent of working files, even through shared helpers. |
| Custom validators | Reuse existing checks when possible. Exercise pass, reject and error cases. Preserve kernel checks on validators and the ban on re-entry. |

## Develop BE with BE

Follow the [contribution guide](CONTRIBUTING.md), [engine checks](engine/CONTRIBUTING.md), [BE and Git workflow](docs/命令行与协作手册.md#三be-与-git-的日常协作) and the [official Agent Skill](skills/bubbleengine/SKILL.md). Inspect the working tree and preserve existing changes. For documentation outside the model, check affected links and examples. Use this workflow for files managed by BE.

1. Use the matching model workspace. For a fresh clone, build a trusted baseline and open the matching `roots/*.bubble` snapshot with `be open` in a new directory outside the checkout. Keep any existing history and drafts intact.
2. Edit handwritten inputs. Assign new files explicitly. Never hand-edit generated `zz_` files, snapshots or database records. Run `gofmt` on changed handwritten Go files, focused tests and `be test --draft SLOT`. Keep refactors related to the task.
3. Preview local publication with `be publish SLOT --preview`. After publication, check that the selection stayed put. Preview adoption using the full returned reference with `be adopt SLOT=REF --preview`. Check affected sites and apply only authorized changes. Use one proposal for coupled changes and review withdrawals separately.
4. Record a real CLI reproduction for changed behavior. Run `be test --force`, export to a new directory, save a snapshot and reopen it independently. Compare the export with the intended sources. Review managed files and the matching root snapshot together. Exercise rollback on a separate copy.
5. In the exported module run `go build ./...`, `go vet ./...` and `go test -count=1 ./...`. Run race tests on a supported setup for concurrency changes. Report the evidence, failures and coverage gaps. Keep private data and raw logs out of commits.

## Test and measure

- Name code by responsibility. Pass dependencies explicitly. Preserve the cause and location of errors. Explain constraints and tradeoffs in comments.
- Reproduce a defect with the smallest test that fails for the right reason. Cover normal, boundary and refusal paths. Derive expectations independently, isolate fixtures and make failures identify the site, rule, expected and actual behavior. Never hide a failure with a weaker assertion, a skipped test, retries or a relaxed contract.
- Test interactions across changed components. For stateful changes exercise relevant interleavings, interrupted writes and [recovery](engine/docs/rebuild.md). Check selection, files, history and permissions after a refusal. Distinguish a refusal from interruption after commit.
- Use Clean and `be explain` to choose a case to investigate. Use [`be debug`](engine/docs/cli.md#隔离调试) on trusted code with explicit inputs and inspect the trace outcome. Keep the stubs, trace and BED watches out of published sources and verification evidence. Reproduce any fix in a normal test with the actual wiring.
- Measure a baseline before changing hot paths, graph traversal, storage, code generation or verification. Alternate comparable runs with the same inputs, toolchain and scope. Separate cold and warm caches. Report sample size, median, spread and relevant resource costs. Fix reproducible regressions or obtain explicit agreement on a measured tradeoff. Mark unmeasured performance as unverified.
- Use `be test --at SLOT --draft SLOT --quick` for local feedback. Inspect `required` and `notRun`. Preserve the full publication and adoption gates. Compare ordinary verification with `be test --force` on equivalent independent copies. Required checks, verdicts, failure locations and final selections must agree. Report executed and reused checks separately. Keep timings out of evidence keys and admission decisions.
- Freeze the consumer's acceptance tests, benchmarks and counterexamples outside the candidate. When optimizing a test, probe or validator, show that it still catches the same defective inputs at the same sites. A faster run that silently loses an obligation is a regression.
- When changing Go emission, compare the single-entry and dual-entry wrappers in the [Python rates example](examples/scripts/python_rates/README.md). Its consumer pins the exact bytes of `zz_bubble.go`, including comments and whitespace. Review any difference before updating [the inventory](examples/scripts/python_rates/consumer/reviewed.json). Never refresh it automatically from candidate output. The [release batch](examples/scripts/release_batch/README.md) has an independent consumer inventory for its Go gate, generated wrapper and three reviewed worker kits. Recheck both layouts with the same BE and runtime tools when their inputs change.
- Read the [command receipt](docs/协议/01-视图与观测回执协议.md) from the top level. Completed checks can accompany `ok=false` if a final recheck fails. Verify the resulting state separately after an interruption. Missing observations mean unknown cost.
- Use shipping, freight and rates for a first run. For changes across consumers, dependency rules, refactoring, performance and Atlas handoffs, start with real engine, Atlas or Guard sites. Keep network delegation and other language runtimes in separate examples.
