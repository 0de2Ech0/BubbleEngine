"""Check the tariff evidence against the supplied snapshots and the consumer's own cases."""
import hashlib
from pathlib import Path
import re
import sys

from records import read, receipt, require, snapshot

HERE = Path(__file__).resolve().parents[2] / "examples/scripts/python_rates"
sys.path.insert(0, str(HERE))
from boundary import digest, runtime
from probe import CASES, mapping

INVENTORY = "example.org/rates/acceptance::TestEntryInventory"
INTERPRETER = "example.org/rates/south::TestInterpreter"


def observations(entries, rows):
    require(entries in (["Rate"], ["Rate", "Express"]) and set(entries) == rows.keys(), "entry mismatch")
    for entry, cases in rows.items():
        require(isinstance(cases, list) and len(cases) == len(CASES), entry)
        for row, (region, grams, cents, code) in zip(cases, CASES):
            calls = {name: int(code != "weight" and name in {entry.lower(), "quote", "exchange"})
                     for name in ("quote", "exchange", *(e.lower() for e in entries))}
            require(row == dict(region=region, grams=grams, cents=cents, code=code, calls=calls)
                    and all(type(row[k]) is int for k in ("region", "grams", "cents"))
                    and all(type(v) is int for v in row["calls"].values()), f"{entry} {region}/{grams}")


def traces(folder, rows, sites):
    for entry, cases in rows.items():
        for i, row in enumerate(cases):
            log = (folder / "logs" / f"{entry}-{i}.out").read_text("utf8")
            require("--- PASS: TestOneCall " in log and re.findall(r"observed (-?\d+) (\w+)", log)
                    == [(str(row["cents"]), row["code"])], f"{entry} sample {i}")
            trace = (folder / "probes" / entry / f"{i}.txt").read_text("utf8").splitlines()
            require(trace[0] == "mode: count", entry)
            for name, site in sites.items():
                prefix = f"example.org/rates/{site['file']}:{site['line'] + 1}."
                require([int(s.split()[-1]) for s in trace if s.startswith(prefix)] == [row["calls"][name]],
                        f"{entry} sample {i} {name} count")


def positions(view):
    return {p["slot"]: p["ref"] for p in view["positions"]}


def check(folder, tool, tool_sha):
    report = read(folder / "result.json")
    rows = read(folder / "observed.json")
    observations(report["entries"], rows)
    require(report["ok"] is True and report["be"] == receipt(folder, "tool")
            and report["be"]["sha256"] == tool_sha, "wrong tariff executable")
    root, original = report["selected"]["."], report["before"]["."]
    release = folder / "python.bubble"
    require(original != root and report["snapshot"] == digest(release) == digest(folder / "reopened.bubble")
            == receipt(folder, "snapshot")["sha256"] and digest(folder / "before.bubble") == digest(folder / "back.bubble")
            and original == report["restored"] == receipt(folder, "rollback-adopt")["root"], "tariff rollback")
    before = snapshot(tool, folder / "before.bubble", original)
    view = snapshot(tool, release, root)
    require(positions(before) == report["before"] and positions(view) == report["selected"]
            == {**report["before"], ".": root, "south": report["selected"]["south"]}, "tariff positions")
    export = folder / "python-export"
    files = {p.relative_to(export).as_posix(): digest(p) for p in export.rglob("*") if p.is_file()}
    require(files == report["files"] == {k: f["sha256"] for k, f in view["files"].items()}, "tariff export")
    require(digest(export / "acceptance/boundary_test.go") == digest(HERE / "consumer/boundary_test.go"),
            "tariff consumer changed")
    requirements = read(folder / "requirements.json")
    approved = read(export / "acceptance/approved.json")
    require(runtime() == report["runtime"] == requirements["runtime"] and requirements["approved"] == approved,
            "runtime or consumer inventory mismatch")
    stamp = (report["runtime"]["sha256"] + "\n").encode()
    reviewed = read(HERE / "consumer/reviewed.json")
    dual = "Express" in rows
    mode = "dual" if dual else "single"
    doc = (export / "south/south_doc.md").read_bytes()
    ref = report["selected"]["south"].encode()
    require(doc.count(ref) == 1 and hashlib.sha256(doc.replace(ref, b"carrier@REF")).hexdigest()
            == reviewed["document"][mode], "unreviewed south document")
    expected = {**reviewed["python"], **(reviewed["dual"] if dual else {}),
                "python.sha256": hashlib.sha256(stamp).hexdigest(), "zz_bubble.go": reviewed["wrapper"][mode],
                "south_doc.md": hashlib.sha256(doc).hexdigest()}
    require(approved["python"] == expected, "unreviewed tariff implementation")
    coverage = mapping(view, export, expected, dual)
    require(coverage == read(folder / "entrypoints.json"), "wrong tariff coverage")
    traces(folder, rows, coverage["go"])
    missing = receipt(folder, "no-python", False)["data"]
    require(report["missingRuntime"] == "refused" and INTERPRETER in missing["verification"]["failed"]
            and missing["root"] == original and missing["candidate"] == root, "runtime refusal missing")
    for suffix in ("", "-history", "-releases"):
        require(receipt(folder, "released" + suffix) == receipt(folder, "refused" + suffix), "runtime refusal")
    for result in (receipt(folder, "adopt")["verification"], receipt(folder, "installed-test"),
                   receipt(folder, "reopened-test")):
        require(result["root"] == root and result["scope"] == ["."] and INVENTORY in report["tests"]
                and sorted(result["required"]) == sorted(result["passed"]) == sorted(result["ran"]) == report["tests"]
                and not result["reused"] and not result["notRun"], "incomplete tariff verification")
    return rows


def check_refusals(folder, cases, tool_sha):
    for name, row in cases.items():
        case = folder / name
        prior = "initial" if row["stage"] == "publish" else "published"
        require(receipt(case, "tool")["sha256"] == tool_sha and receipt(case, prior)["root"] == row["root"], name)
        for suffix in ("", "-history", "-releases"):
            require(receipt(case, prior + suffix) == receipt(case, "refused" + suffix), name)
        raw = receipt(case, row["stage"], False)
        data = raw.get("data") or {}
        if row["stage"] == "adopt":
            published = receipt(case, "publish")
            require(data["base"] == published["root"] == row["root"]
                    and data["ref"] == published["ref"] and data["candidate"] == published["candidate"], name)
        failed = data.get("verification", {}).get("failed") or []
        rejected = [v for v in data.get("architecture") or [] if v["status"] == "reject"]
        require(row["failed"] == failed and row["rejected"] == rejected, name)
        if name == "shared-implementation":
            require("bypass the checked port" in raw["error"], name)
        elif name == "wrong-interpreter":
            require(INTERPRETER in failed, name)
        elif name in ("missing-guard", "read-only"):
            part, port = (".#1", "Express") if name == "missing-guard" else (".#2", None)
            require(len(rejected) == 1 and tuple(rejected[0].get(k) for k in ("owner", "rule", "part", "port"))
                    == (".", "checked_rates", part, port), name)
        else:
            file = "extra.go" if name == "unexpected-export" else "tariff.py"
            require(failed == [INVENTORY] and "unreviewed " + file in raw["error"], name)
