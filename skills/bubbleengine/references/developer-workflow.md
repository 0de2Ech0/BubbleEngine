# Constrained Developer Workflow

Use this reference when implementing a scoped change inside a Bubble without altering architecture ownership or bypassing contracts.

## 1. Before Editing

- Confirm the task runs in an isolated BE workspace (opened from the target snapshot, outside the Git checkout).
- Run `be --human status --files` and record the baseline `data.ref` from `be inspect SLOT`.
- Check whether sibling sites share the same `ref` and whether consumer tests or architecture rules constrain this slot.
- Never touch files outside your assigned scope, and never edit any `generated: true` file reported by `be where` (including `zz_*.go`, `zz_input_*.txt`, and `*_doc.md`), `.bubble` files, or identity files.
- Check whether the workspace is in **personal** mode or **managed** mode (`be team`) **before** editing—direct `be test --draft` and `be publish` are rejected in managed mode.

## 2. Edit & Feedback Loop (By Mode)

### Personal Mode

1. Edit only handwritten source and test files under your target slot.
2. Run formatting and focused native checks:
   ```text
   gofmt -w <changed-go-files>
   go test -count=1 ./<package>
   ```
3. Run scoped BE feedback (keep one `--at` only; duplicate `--at` is rejected):
   ```text
   be test --at SLOT --draft SLOT --quick
   ```
4. Read the receipt carefully:
   - `data.quick` is `true`; inspect `required`, `ran`, `reused`, and `notRun`.
   - `observations` at the top level gives `commandMs` / `executeMs`. `processCpu` accompanies Go driver processes (so it can appear even when only `go build` ran, including a failed build), whereas `packagesMs` / `testsMs` only appear when tests actually ran.
   - **Whole-project build still ran or was reused**; fix compilation/import errors even outside your slot's tests.
   - Remember: `--quick` does **not** prove ancestor or consumer requirements pass.
5. Diagnose unexpected reruns or contract failures (read-only / disposable):
   - Use `be explain --draft SLOT` to inspect reuse misses, transitive input deltas, untracked effects, and capability ceiling conflicts without running project code.
   - In trusted personal projects only, use `be debug --at SLOT.GIVE` (or `--func SLOT.NAME` for a handwritten function) to reproduce calls and three-phase contract traces with typed stubs. Debug traces never write verification evidence.
   - Draft-only scalar watches use a standalone `//bed:watch name` comment line; clear the marker back to a blank line (preserving line numbers) and retest before publishing.

### Managed Mode (`be team`)

Direct `be test --draft` and `be publish` are rejected. Instead:
1. Run `be draft SLOT <dir>` to extract editable handwritten files.
2. Edit files in `<dir>` and run `be stage <draft-id>` (or `be change <proposal> --stage DIGEST` for proposals).
3. Hand the stage ID to a **separate** authorized reviewer (`be proposal`, `be review [--publish]`, `be apply`).

## 3. Publishing & Handing Off (Personal Mode)

- **Preview publication**: `be publish SLOT --preview` (pass `--add SLOT:file` for each new file; `--tree` only for composite edits).
- **Publish**: `be publish SLOT`. Save the full returned `data.ref` (`id@64hex`). Verify `be inspect SLOT` still points to the old selected version.
- **Preview then actually adopt**: run `be adopt SLOT=FULL_REF --preview`, inspect `affected`, `lost`, `withdrawals`, and `forecast`, then execute `be adopt SLOT=FULL_REF` (only if authorized and clean) and confirm `be inspect SLOT` now reports `FULL_REF`.
- Always follow confirmed adoption with a full-root check (`be test --force`) before final export/snapshot handoff.

## 4. Handling Refusals (Exit Code `3`)

| Symptom | Right Action |
| --- | --- |
| Missing consumer test or architecture rule violation | Identify the owner in `architecture` / `guide`; supply the missing test in a joint proposal—do NOT remove the rule |
| Forbidden import (`os`, `store`, `transfer`, etc.) | Remove the offending import or move side effects behind the authorized boundary |
| `lost` or `withdrawals` listed | Stop and escalate to the contract owner; never try to hide the loss |
| `duplicate --at` | Pass at most one `--at` flag per `be test` invocation |
| `committed` / `pending` after crash | Stop writes, run `be status --files`, then `be recover`; do NOT re-publish blindly |
| `unreviewed zz_bubble.go` / `unreviewed south_doc.md` | Review byte-level diffs and confirm invariants before touching `reviewed.json` |
| `remove the draft BED directive before publication` | Replace each standalone `//bed:watch` line with a blank line (preserving line numbers), retest, then publish |
