# Release batch

A caller wants the length of the acceptable prefix of a release list. With limit `8` and input `1.2.0,2.0.0,0.9.0` it must get **2 and the direct error `domain.TooOld`**. Losing the count or replacing the error with a string breaks the caller. [Eight cases](consumer/testdata/batches.json) exercise the count, phase and actual calls into a worker.

The Go caller keeps the tests, the minimum version (`1.2.0`) is a packaged resource, and the gate keeps the `Check(int, string) (int, error)` port. The root checks all three bindings. A nonpositive limit fails before a worker runs. An empty list returns zero and trips the result check. An older version preserves the prefix and runs the failure observer. The input grammar is bounded to decimal triples with at most three digits per part. See [input.go](common/input.go).

## Run from a clean checkout

Use trusted sources and tools. Install the Go version in [engine/go.mod](../../../engine/go.mod), Python 3.10+ with pip, Node.js 24 with npm and Rust with Cargo and a native linker. Use `python3` from PATH on Linux or `python.exe` on Windows. Keep the output directories new, outside the checkout. On Windows use `..\be.exe` for the compiled tool.

```sh
(cd engine && go build -trimpath -buildvcs=false -o ../../be ./cmd/be)
python3 -B examples/scripts/release_batch/native.py ../batch-cache
python3 -B examples/scripts/release_batch/exercise.py ../batch-run --be ../be --cache ../batch-cache
python3 -B ci/conformance/run.py ../batch-report --be ../be --batch ../batch-run
```

Only `native.py` needs registry access. It verifies the [three pinned archives](packages.json). The offline exercise uses an existing cache. Append `--language python`, `--language typescript` or `--language rust` to both preparation and exercise to try a single worker. The `--batch` conformance check needs all three, their original host runtimes and the same BE executable. Keep the output directories intact.

Each trial starts with the native Go gate, checks rejected replacements, publishes the chosen gate locally, adopts its exact reference, moves it from `gate` to `internal/cohort/gate`, reopens the snapshot and rolls back in the original library. All child references and the stored gate sources stay fixed across the move. Read `<language>/result.json` alongside the raw command logs.

## Run an export without BE

The delivered application needs the matching worker kit. For the relocated Python example, from the checkout root on Linux use

```sh
run="$(cd ../batch-run/python && pwd)"
(cd "$run/relocated" && PATH="$run/nested:$PATH" GOWORK=off go run ./cmd/batch)
```

The output is `2 old`. On PowerShell prepend the absolute `nested` directory to `$env:PATH` with `[IO.Path]::PathSeparator` for the duration of the command. For `native` use `first` instead of `nested`. The worker and its assets are in `be-release-batch` under that directory. The snapshot contains logical sources, lock files and approved hashes. It does not install a toolchain or carry the built kit. Changing the host executable or worker tree requires review and a new host-specific selection.

## Scope of the reference adapters

| Worker | Native inputs and exercised boundary |
| --- | --- |
| Python | pip verifies a hashed pure wheel, loaded directly under isolated Python. The entry uses relative and absolute imports and package resources. |
| TypeScript | Offline `npm ci` installs a local archive without lifecycle scripts. Node strips types and runs ESM with separate type and value imports and an awaited result. No `tsc` type check is implied. |
| Rust | Cargo builds an offline locked path dependency from the verified crate. The worker uses a trait, `Result` and `include_str!`. |

[Projection](native.py) rewrites only reviewed declarations and checks the inverse transformation. Go launches a separate worker process, checks the worker tree and executable, and maps a small explicit wire protocol. The capability stays `unknown`. A project banning `os/exec` rejects the replacement before tests. The [consumer inventory](consumer/reviewed.json) pins the reviewed bridge, sources, assets, lock and generated wrapper. Review changes independently, including any wrapper whitespace or generated documentation changes. Only the embedded version reference in `gate_doc.md` is normalized.

The ten negative candidates cover bypasses, aliases, dynamic calls, changed dependencies, locks, assets and runtime files, shared implementations, missing bindings and denied process use. A separate adoption check removes the runtime. Test-time inventory checks detect drift in trusted builds. They cannot sandbox untrusted native code or protect a host modified during execution. The local records are unsigned. See [protocol 03](../../../docs/协议/03-语言适配器与入口覆盖协议.md) for capability boundaries.
