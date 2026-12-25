# Working on BubbleEngine

BubbleEngine (BE) lets people and coding assistants change one use site while keeping the consumer's requirements enforceable across versions. If a new site lacks a required test, which rule will catch the omission?

## Understand the change

Read the [refund example and project goals](README.md) and the [architecture map](engine/docs/model.md) on first contact. Follow the affected command through the implementation to the component that makes the decision. Check the [supported contracts](engine/docs/checks.md) when changing a boundary. Distinguish current behavior from roadmap items.

Before changing behavior, identify the requirement owner, the selected version at each affected site, the callers, and one counterexample that would expose a bad change. Use `be inspect`, `be graph` or a small reproduction to resolve uncertainty. Revisit only the relevant boundaries for follow-up edits.

## Design around ownership

- Keep a Bubble's identity, its immutable version, its use sites and the exported files distinct. Check sibling selections and ancestor requirements when changing one site.
- Look for an existing port, component, validator or fixture first. For example, model selection and validator replacement share `compat.Compatible`. Reuse behavior that should evolve together. Express local differences through wiring, selection or policy. Introduce a Bubble when it needs independent selection, replacement or verification. Keep local helpers with their owner.
- Keep each decision in one place. The CLI gathers intent. Plugins may analyze, display and draft. BE checks the complete candidate and applies selections through `Repo.Apply`. Preserve capability limits and independent review. Keep filesystem and process effects explicit, including transitive dependencies.
- Keep `internal/store` focused on transactions. Use `Repo.ReadConsistent` for locked reads and `Repo.CommitDelivery` for immutable objects and a receipt. Keep offline protocols in `internal/transfer` and deterministic decisions in `internal/provenance`. Do not move a protocol into storage to reach private methods. Cross-repository synchronization, automatic fork merging and contributor accounting are outside the storage kernel. Explain any new storage primitive and test its refusal and interruption boundaries.
- Keep exported programs buildable, testable and runnable with native tools, without a BE installation, a project database or plugins.

## Choose contracts by risk

Prefer native BE contracts for obligations that must survive replacement. Use the phases that apply. Cover state, concurrency and business conditions outside the supported contract model with explicit code and tests.

| Concern | What to check |
| --- | --- |
| Runtime | A `before` rejection calls the target zero times. An `after` rejection preserves the actual result with the contract error. For `on_failure`, check the original cause, partial results and permitted responses. |
| Retry and recovery | Bound retries to one layer. Require repeat-safe behavior and inputs free of mutable references. Check recovered and default values against result constraints. Business writes do not roll back automatically. |
| Test ownership | Providers test internal invariants. Consumers keep acceptance tests across upgrades. For `model.Readable`, the model checks the current format and the engine root checks that a future format is unsupported. |
| Architecture | Encode durable coverage and dependency rules at their owner. A new quote provider must satisfy the shop's refund rule. Keep compatibility checks independent of working files, even through shared helpers. |
| Custom validators | Reuse existing checks when possible. Exercise pass, reject and error cases. Preserve kernel checks on validators and the ban on re-entry. |

## Develop BE with BE

Follow the [contribution guide](CONTRIBUTING.md), [engine checks](engine/CONTRIBUTING.md) and [BE and Git workflow](docs/Git协作.md). Inspect the working tree and preserve existing changes. For documentation outside the model, check affected links and examples. Use this workflow for files managed by BE.

1. Use the matching model workspace. For a fresh clone, build a trusted baseline and open the matching `roots/*.bubble` snapshot with `be open` in a new directory outside the checkout. Keep any existing history and drafts intact.
2. Edit handwritten inputs. Assign new files explicitly. Never hand-edit generated `zz_` files, snapshots or database records. Run `gofmt` on changed handwritten Go files, focused tests and `be test --draft SLOT`. Keep refactors related to the task.
3. Preview local publication with `be publish SLOT --preview`. After publication, check that the selection stayed put. Preview adoption using the full returned reference with `be adopt SLOT=REF --preview`. Check affected sites and apply only authorized changes. Use one proposal for coupled changes and review withdrawals separately.
4. Record a real CLI reproduction for changed behavior. Run `be test --force`, export to a new directory, save a snapshot and reopen it independently. Compare the export with the intended sources. Review managed files and the matching root snapshot together. Exercise rollback on a separate copy.
5. In the exported module run `go build ./...`, `go vet ./...` and `go test -count=1 ./...`. Run race tests on a supported setup for concurrency changes. Report the evidence, failures and coverage gaps. Keep private data and raw logs out of commits.

## Test and measure

- Name code by responsibility. Pass dependencies explicitly. Preserve the cause and location of errors. Explain constraints and tradeoffs in comments.
- Reproduce a defect with the smallest test that fails for the right reason. Cover normal, boundary and refusal paths. Derive expectations independently, isolate fixtures and make failures identify the site, rule, expected and actual behavior. Never hide a failure with a weaker assertion, a skipped test, retries or a relaxed contract.
- Test interactions across changed components. For stateful changes exercise relevant interleavings, interrupted writes and [recovery](engine/docs/rebuild.md). Check selection, files, history and permissions after a refusal. Distinguish a refusal from interruption after commit.
- Measure a baseline before changing hot paths, graph traversal, storage, code generation or verification. Alternate comparable runs with the same inputs, toolchain and scope. Separate cold and warm caches. Report sample size, median, spread and relevant resource costs. Fix reproducible regressions or obtain explicit agreement on a measured tradeoff. Mark unmeasured performance as unverified.
- Compare incremental verification with `be test --force` on equivalent independent copies. Required checks, verdicts, failure locations and final selections must agree. Report executed and reused checks separately. Skipping obligations invalidates a speedup.
- Use shipping, freight and rates for a first run. For changes across consumers, dependency rules, refactoring, performance and Atlas handoffs, start with real engine, Atlas or Guard sites. Keep network delegation and other language runtimes in separate examples.
