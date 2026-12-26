# Architect & Maintainer Workflow

Use this reference when designing Bubbles, setting contracts/architecture rules, reviewing proposals, using Atlas/Guard, or syncing managed roots back to Git.

## 1. Design Around Ownership

- **When to introduce a Bubble**: Only when a responsibility needs independent selection, replacement, or verification. Reuse existing ports, components, or validators—for example, `selection/compat` (`internal/selection/compat`) and `command/compat` (`cmd/be/internal/compat`) independently pin the same immutable `compat` version enforced by the root rule `one_decision` (`paired`), so updates must publish once and jointly adopt both sites (`be adopt selection/compat=REF command/compat=REF`).
- **Keep layers clean**:
  - `repository/store` (`internal/repository/store`): single commit point (`Repo.Apply`), locked metadata reads (`ReadConsistent`), delivery registration (`CommitDelivery`). No protocols, sync, or fork-merging here.
  - `repository/provenance` (`internal/repository/provenance`): pure deterministic memory logic. No `os`, `store`, or `transfer` (even transitively or in tests).
  - `repository/transfer` (`internal/repository/transfer`): archive/bundle I/O and size budgets.
  - `verification/events` (`internal/verify/events`): pure in-memory `go test -json` parser leaf (`no_files`, `no_driver`, `event_tests`, `no_toolchain`).
- **Choose contracts by risk**:
  - `run`: `before` (zero target calls on reject), `after` (preserves actual value + contract error), `on_failure` (typed declared failures only; bound retries to one layer; business writes do not roll back automatically).
  - `test`: consumer-owned acceptance tests survive implementation replacement (`equal/1` or custom `Verify` with `pass`/`reject`/`error` examples).
  - `architecture`: `timing=architecture`, `target=self`, version 1 assertions (`for`/`require`/`forbid`/`allowEmpty`) over `position`, `port`, `wire`, `binding`, `effect`, `dependency`, `surface`.

## 2. Joint Proposals & Reviews

Use `be plan` when changing slots, wiring, contracts, and selections together so the whole candidate is checked atomically:

```text
be plan --slot west=north --out ../channel.json
be view --plan ../channel.json --out ../gap.json
atlas ../gap.json --at west.Quote --guide ../gap.guide.md
guard ../gap.json --from ../channel.json --group returns --template north_refund --out ../joint.json
be change ../joint.json --preview
```

- Check `changes`, `writes`, `affected`, `architecture`, `lost`, `withdrawals`, and `blocked` in the preview.
- **Personal mode**: confirm with `be change <proposal> --confirm DIGEST` (add `--withdraw WITHDRAW_DIGEST` only after explicitly reviewing architecture withdrawals).
- **Managed mode**: developer stages with `--stage DIGEST`; a separate authorized reviewer runs `be proposal STAGE`, `be review STAGE` (or `be review STAGE --publish` when `published/1` requires publication), and `be apply STAGE`.
- Do NOT rely on Guard group records (`*.group.json`) as authorization.

### Position-Independent Placement & Packaging

For Go components packed with logical `targets`:
- Intake a new project with `be import <dir> --id <id> --portable [--preview | --expect DIGEST]`.
- Migrate an existing root by running `be test --draft . --portable`, `be publish . --portable --preview`, `be publish . --portable`, then `be plan --portable REF --out ../pack.json` and reviewing via `be change ../pack.json --preview` (use `be plan --portable OLD_REF` for an exact reverse conversion).
- Reorganize layout or wiring with `be plan --move SLOT=DIR`, `be plan --relocate OLD=NEW[:DIR]`, `be plan --target OWNER:NAME=SLOT` / `--untarget`, and `be plan --link OWNER:NEED=GIVE` / `--unlink`.
- In previews, verify `changes` (`beforeDir`/`afterDir`), `publicChanges`, `sources` (immutable stored bytes per `ref`) vs `files` (projected checkout bytes per path), and capability bounds (`verify.Limit` rechecks realized native files even when child pins stay unchanged). Note that packed Go components still reject multiple active Go package owners in one directory and cross-component `//go:embed` (keep production assets in `assets/` and fixtures in `testdata/`).

### Diagnose a candidate before publishing

- Use `be explain --plan FILE` to locate changed inputs, requirement owners and effect paths. Missing evidence and changed inputs are distinct. A forecast cannot authorize a change.
- In a personal project, `be debug --at SLOT.GIVE --out NEW_DIR` writes a standalone Go reproduction. Supply `--args` and `--stub` to set concrete inputs. Keep the output private. Use `--run` only on trusted code. Compare the same inputs with `--raw` and inspect `trace.calls` and rule owners. `--func SLOT.NAME` selects a handwritten function and its local declarations.
- Only `--draft SLOT` reads a work-in-progress watch. Keep `//bed:watch name` on its own statement line. Leave a blank line in its place before publishing. Retest the complete candidate. Neither a trace nor a Clean recommendation replaces verification.

Use `be debug --bench --expect JSON --out NEW_DIR` with fixed scalar inputs. Run `examples/scripts/bench_ab.py` on one implementation draft with unchanged tests, consumers, stubs and expected results. Keep negative examples outside the candidate and check the full root with real providers. Review `be test --force`, a warm run and a matching Clean report before accepting a measured change.

For Go modules with dependencies, prepare `go.mod`, `go.sum` and `vendor/` with Go outside BE. Inspect `graph.dependencies` and the affected test inputs. Check a native `-mod=vendor` export with an empty module cache. Explicit dependency permission never proves purity.

## 3. Clean Git Root Synchronization

Tracked roots in this repository:
- `engine/` ↔ `roots/engine-0.6.bubble`
- `plugins/atlas/` ↔ `roots/atlas.bubble`
- `plugins/clean/` ↔ `roots/clean.bubble`. Keep the `quality` pin aligned with Atlas and check actual timing samples separately from the view forecast.
- `plugins/guard/` ↔ `roots/guard.bubble`

Steps:
1. Check baseline cleanliness: `be view --snapshot roots/<name>.bubble --out ../base.json` then `atlas ../base.json --checkout <dir> --json ../base-check.json` (`matched == total`, empty `drift`, zero `extra`/`special`).
2. After adopting inside the isolated workspace, run `be test --force`, `be export ../out`, and `be snapshot ../next.bubble`.
3. Compare `git diff --no-index -- <dir> ../out`, build the pair view with `be view --before roots/<name>.bubble --snapshot ../next.bubble --out ../pair.json`, and run `atlas ../pair.json --checkout ../out --pr ../pair.md`.
4. Copy verified changes (including generated `zz_*` and `*_doc.md`, handling deletions explicitly) plus `../next.bubble` into the Git checkout.
5. Re-verify `atlas ../pair.json --checkout <dir>`, check `git diff --cached --check`, and summarize old/new roots, direct edits, ancestor updates, verification scope, and rollback result.
6. **Never hand-merge `.bubble` snapshots, generated files, or pinned digests.** Resolve conflicts in handwritten sources inside a fresh workspace opened from the chosen root and re-run proposals/verification.
