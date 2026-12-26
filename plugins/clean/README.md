# Clean

Clean reviews **one BE view**. It shows which consumers share a version,
which wires deserve a second look and where tests spent time. It has no
admission authority, runs no project code and never edits the model.

Build with Go 1.27.5 from this directory. Put the executable outside the
checkout, for example with `go build -o /tmp/clean .`. With `be` and `clean` on
your path, run the following from a trusted BE workspace. Use new output
names and a quiet detached checkout. These examples use a POSIX shell.

```sh
out=$(mktemp -d)
be view --out "$out/view.json"
be export "$out/src"
be test > "$out/run.json"
clean "$out/view.json" --checkout "$out/src" --receipt "$out/run.json" \
  --json "$out/report.json" --md "$out/review.md"
```

For a snapshot, `be view --snapshot FILE --out VIEW` plus `clean VIEW`
works without running any tests. On the engine, try `clean VIEW --at
selection/compat --md -`. Follow its caller and compare the other use at
`command/compat`. Findings are scoped to this subtree. Peer references,
incoming edges, checkout totals and original receipt counts remain global.

## Reading a review

- **Architecture.** Positions join direct local production imports and BE
  wires, counting each neighbor once. Test imports are separate. A large
  fan-in or fan-out (`--fan 8` or more) is a prompt to inspect ownership.
  Multiple local names pointing at the same provider may be intentional.
  The first unknown static path and the fraction of positions with unknown
  needs describe the model. The forecast separately counts packages where
  BE explicitly reported `untracked effects via …`. Neither proves a
  runtime effect. A declared read warrants review only when all known
  production needs are pure and none is unknown.
- **Code.** The checkout walker skips metadata and excludes mismatched,
  generated, fixture and vendor files from Go measurements. Physical
  locations ignore line directives. Complexity starts at one and adds
  branches, loops, non-default cases, `&&` and `||` outside anonymous
  functions. Thresholds are strict (`--max-complexity 12`, `--max-lines 80`).
  Coverage counts nonempty doc comments on exported functions and methods
  with bodies across build targets. A give with no BE caller or binding
  can still serve native clients. The unused-need hint requires a complete,
  matching set of handwritten Go files at that position, including tests.
  Even then check generated consumers manually.
- **Tests.** Clean flags process-wide writes in parallel tests and their
  subtests. It follows inline `t.Cleanup(func() { … })` callbacks and
  `defer func() { … }()` in the same test, even before `t.Parallel()`.
  These are syntactic leads. The check skips arbitrary callbacks and cannot
  trace all aliases, helper calls, branches or goroutines. Review empty
  tests, tests that only log literals and matching formatted bodies within
  one position. Preserve separate cases, build targets and independent
  consumers.
  `--negative FILE` checks an exact root coverage binding, for example
  `examples/projects/freight/negative.json` from the source distribution.
  Compare the requested case, both versions, matching test attachments and
  BE's architecture decisions separately.
- **Observations.** Supply the complete schema 1 `be test` receipt for the
  same root. A refusal, a prediction or reused evidence supplies no new
  timing. Package times require at least one executed test. The default
  `--slow-ms 100` includes the threshold. A reported zero is a sample.
  Missing data remains unknown. Package, test and subtest times overlap.
  Use repeated, interleaved fixed benchmarks for optimization decisions.

## Output and boundaries

JSON report version 1 goes to stdout by default. Use `--md -` for a note,
or name one or both files. Clean refuses an existing file, metadata path,
duplicate destination or output inside the checkout passed to `--checkout`.
Inputs must be regular files up to 128 MiB each. Inspection is limited to
32 MiB per Go file. Use a stable local directory. A late write error can
leave partial reports. Exit 0 includes findings, exit 2 indicates an input
or I/O error. Never treat a report as a proof or authority to remove tests.

The `entry` Bubble owns files and arguments. It calls `scan.Inspect` over a
BE wire. Pure `review` processes facts and produces the note. `quality`
shares an exact immutable version with Atlas, whose existing `--quality`
output remains available. Each module builds independently. To enforce a
project rule, have its owner publish and bind a standard BE contract.
