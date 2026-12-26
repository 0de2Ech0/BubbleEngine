"""Alternate one selected Bubble and its local draft. Trusted projects only."""
import argparse
import json
from pathlib import Path
import re
import statistics

from demo import be, digest, read, require, run, save


def contents(root):
    return {p.relative_to(root).as_posix(): digest(p) for p in root.rglob("*") if p.is_file()}


def freeze(tool, project, work, slot):
    status = be(tool, project, "status", "--files")
    files = status["files"]
    require(files["modified"] and not any(files[k] for k in ("untracked", "missing", "generated")),
            "prepare one implementation draft without additions or missing files")
    view = work / "selected.json"
    be(tool, project, "view", "--out", view)
    selected = read(view)
    require(status["root"] == selected["root"], "selection changed")
    for name in files["modified"]:
        f = selected["files"][name]
        require(f["owner"] == slot and not f["generated"] and name.endswith(".go")
                and not name.endswith("_test.go") and not name.startswith("vendor/"),
                f"outside the measured implementation: {name}")
    return status


def projection(tool, project, work, label, slot, flags):
    folder = work / label
    draft = ["--draft", slot] if label == "B" else []
    report = be(tool, project, "debug", "--bench", "--out", folder, *flags, *draft,
                receipt=work / (label + ".json"))
    require(report["benchmark"] and report["advisory"] and report["draft"] == bool(draft)
            and report["slot"] == slot and "verification" not in report, "unexpected debug result")
    return dict(report=report, files=contents(folder))


def sample(work, label, project, milliseconds, iteration):
    root = work / label
    pkg = project["report"]["command"][-1]
    mode = "vendor" if (root / "vendor/modules.txt").is_file() else "readonly"
    out = run(root, "go", "test", "-count=1", "-mod=" + mode, "-run=^$",
              "-bench=^BenchmarkBubble$", "-benchmem", f"-benchtime={milliseconds}ms", pkg)
    (work / f"{iteration}-{label}.txt").write_text(out + "\n", encoding="utf8")
    rows = re.findall(r"^BenchmarkBubble(?:-\d+)?\s+(\d+)\s+([\d.]+) ns/op\s+"
                      r"(\d+) B/op\s+(\d+) allocs/op\s*$", out, re.M)
    require(len(rows) == 1 and contents(root) == project["files"], "missing row or changed benchmark")
    n, ns, size, count = rows[0]
    return {"iterations": int(n), "ns/op": float(ns), "B/op": int(size), "allocs/op": int(count)}


def measure(tool, project, work, slot, flags, pairs, milliseconds):
    require(not work.is_relative_to(project), "choose an output outside the repository")
    work.mkdir()
    initial = contents(project)
    status = freeze(tool, project, work, slot)
    runs = {k: projection(tool, project, work, k, slot, flags) for k in "AB"}
    a, b = [runs[k]["report"] for k in "AB"]
    require(a["selected"] == a["root"] == b["selected"] == status["root"]
            and a["ref"] != b["ref"], "expected a distinct implementation draft")
    for field in ("signature", "stubs", "entry", "raw", "function", "command"):
        require(a[field] == b[field], "changed boundary: " + field)
    # Keep the first pair as warm-up data. Never retry or discard a failed run.
    samples = []
    for i in range(pairs + 1):
        order = "BA" if i % 2 == 0 else "AB"
        samples.append({k: sample(work, k, runs[k], milliseconds, i) for k in order})
    require(contents(project) == initial, "project or evidence changed while measuring")
    medians = {}
    for metric in ("ns/op", "B/op", "allocs/op"):
        def series(key):
            return [pair[key][metric] for pair in samples[1:]]
        medians[metric] = {k: statistics.median(series(k)) for k in "AB"}
        medians[metric]["pairedDelta"] = statistics.median(y - x for x, y in zip(series("A"), series("B")))
    return save(work / "summary.json", dict(advisory=True, tool=be(tool, project, "version"),
                go=run(work, "go", "version"), flags=flags, milliseconds=milliseconds,
                status=status, runs=runs, warmup=samples[0], pairs=samples[1:], medians=medians))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("project", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--be", required=True, type=Path)
    target = parser.add_mutually_exclusive_group(required=True)
    target.add_argument("--at")
    target.add_argument("--func")
    parser.add_argument("--args", default="[]")
    parser.add_argument("--expect", required=True)
    parser.add_argument("--stub", action="append", default=[])
    parser.add_argument("--raw", action="store_true")
    parser.add_argument("--pairs", type=int, default=6)
    parser.add_argument("--ms", type=int, default=200)
    opts = parser.parse_args()
    require(opts.pairs >= 2 and opts.ms > 0, "use at least two pairs and a positive duration")
    name = opts.at or opts.func
    flags = ["--at" if opts.at else "--func", name, "--args", opts.args, "--expect", opts.expect]
    if opts.raw:
        flags.append("--raw")
    for stub in opts.stub:
        flags.extend(["--stub", stub])
    slot = name.split(".", 1)[0]
    result = measure(opts.be.resolve(), opts.project.resolve(), opts.output.resolve(),
                     "." if slot == "self" else slot, flags, opts.pairs, opts.ms)
    print(json.dumps(read(result)["medians"], indent=2))
    print(result)


if __name__ == "__main__":
    main()
