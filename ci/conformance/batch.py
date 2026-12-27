"""Reconcile trusted local records with live source, snapshots and worker files."""
import hashlib
import os
from pathlib import Path
import re
import shutil
import sys

from records import read, receipt, require, snapshot

HERE = Path(__file__).resolve().parents[2] / "examples/scripts/release_batch"
sys.path.insert(0, str(HERE))
from native import ENTRY, LAYOUTS, LOCK, PACKAGES, digest, fingerprint, inventory, links, translate

STAGES = dict.fromkeys(("alias", "dynamic", "bypass", "asset", "unapproved", "runtime", "lock"), "tests")
STAGES.update(unguarded="architecture", shared="projection", **{"no-process": "architecture"})


def verify_rows(rows, tool, original, restricted):
    require(rows.keys() == STAGES.keys(), "need all batch rejections")
    for tag, stage in STAGES.items():
        row = rows[tag]
        root = restricted if tag == "no-process" else original
        require(row.get("unchanged") is True and row.get("stage") == stage and row.get("tool") == tool
                and row.get("root") == root and re.fullmatch("[a-f0-9]{64}", row.get("receipt") or ""), tag)


def rejected(folder, summary, language):
    rows = summary["refusals"]
    restricted = receipt(folder, "restricted-init")["root"]
    verify_rows(rows, summary["be"], summary["baseline"], restricted)
    inputs = {"alias": "assets/" + ENTRY[language], "dynamic": "assets/" + ENTRY[language],
              "bypass": "check.go", "lock": "assets/" + LOCK[language],
              "asset": "assets/minimum.txt", "unapproved": "assets/dependency.json"}
    for tag, row in rows.items():
        require(row["receipt"] == digest(folder / "logs" / (tag + ".out")), tag)
        raw = receipt(folder, tag, False)
        data, message = raw.get("data") or {}, raw["error"]
        require(row["candidate"] == data.get("root"), tag)
        for part in ("files", "history", "versions"):
            before = receipt(folder, tag + "-before-" + part)
            require(before == receipt(folder, tag + "-after-" + part), tag)
            if part == "files":
                require(before["root"] == row["root"] and not any(before["files"].values()), tag)
        if tag in inputs:
            require("unreviewed " + inputs[tag] in message and
                    "example.org/releases/cmd/batch::TestEntryInventory" in data["failed"], tag)
        elif tag == "runtime":
            require("runtime files mismatch" in message and
                    "example.org/releases/gate::TestWorker" in data["failed"], tag)
        elif tag == "shared":
            require("gate.Other" in message and "bypass" in message, tag)
        else:
            reason = "os/exec" if tag == "no-process" else '"phase":"before"'
            require(not data["ran"] and not data.get("processes") and any(
                r["status"] == "reject" and r["rule"] == "checked_batch" and r["owner"] == "."
                and r["at"] == "gate" and reason in r["reason"] for r in data["architecture"]), tag)


def worker(folder, language, layout, target, stamp):
    kit = folder / ("first" if layout == "gate" else "nested") / "be-release-batch"
    entry = kit / "releasekit" / layout / ENTRY[language]
    name = {"python": "python" if os.name == "nt" else "python3",
            "typescript": "node", "rust": "release-batch"}[language] + (".exe" if os.name == "nt" else "")
    require(os.path.normcase(stamp["name"]) == name, "unexpected worker name")
    program = kit / name if language == "rust" else Path(shutil.which(name) or "missing")
    require(stamp["language"] == language and stamp["layout"] == layout
            and digest(entry) == stamp["entry"] and digest(program) == stamp["executable"]
            and fingerprint(inventory(kit)) == stamp["tree"], "worker mismatch")
    sources = target / layout / "assets"
    require(digest(kit / LOCK[language]) == stamp["lock"] == digest(sources / LOCK[language])
            and read(sources / "dependency.json") == PACKAGES[language]
            and translate(entry.read_bytes(), links(language, layout), True)
            == (sources / ENTRY[language]).read_bytes(), "source or dependency mismatch")


def verify_delivery(folder, summary, view, language, layout, tag, stamp):
    target = folder / tag
    rows = {k: f["sha256"] for k, f in view["files"].items()}
    require(rows == inventory(target) and summary[tag]["tree"] == fingerprint(rows), "export mismatch")
    app = folder / (tag + "-batch" + (".exe" if os.name == "nt" else ""))
    require(digest(app) == summary[tag]["executable"], "different native executable")
    approved = target / "cmd/batch/approved.json"
    runtime = target / layout / "assets/runtime.json"
    require(digest(approved) == summary["consumer"] and read(runtime) == summary["workers"], "inventory mismatch")
    gate = next(p for p in view["positions"] if p["slot"] == "gate")
    require(gate["ref"] == summary["pin"] and gate["dir"] == layout and
            view["surfaces"]["gate"]["declared"] == "unknown", "wrong placement or capability")
    reviewed = read(HERE / "consumer/reviewed.json")
    allowed = {**reviewed["bridge"], **reviewed[language], **reviewed["generated"],
               "assets/runtime.json": digest(runtime)}
    require(read(approved) == dict(worker=allowed, go={**reviewed["go"], **reviewed["generated"]}),
            "consumer approved a different entry")
    actual = inventory(target / layout)
    md = "gate_doc.md"
    body = (target / layout / md).read_bytes()
    ref = gate["ref"].encode()
    require(body.count(ref) == 1, "missing document identity")
    actual[md] = hashlib.sha256(body.replace(ref, b"gate@REF")).hexdigest()
    require(actual == allowed, "entry differs from reviewed implementation")
    worker(folder, language, layout, target, stamp)
    tests = read(HERE / "consumer/testdata/batches.json")
    observations = [[x["outcome"], str(x["count"]), str(x["calls"])] for x in tests]
    log = (folder / "logs" / (tag + "-tests.out")).read_text("utf8")
    actual = [list(row) for row in re.findall(r"batch/1 result (\w+) (\d+) (\d+)", log)]
    require(observations == actual == summary[tag]["rows"] and
            (folder / "logs" / (tag + "-run.out")).read_bytes().strip() == b"2 old", "lost partial result")


def lifecycle(folder, report):
    original, selected, moved = (report[k] for k in ("baseline", "candidate", "moved"))
    for tag in ("release-preview", "publish", "adopt-preview", "no-runtime", "adopt"):
        ok = tag != "no-runtime"
        raw = receipt(folder, tag, ok)
        record = raw if ok else raw["data"]
        require(record["base"] == original and record["candidate"] == selected and record["ref"] == report["pin"]
                and record["root"] == (selected if tag == "adopt" else original), tag)
    for part in ("files", "history", "versions"):
        require(receipt(folder, "published-" + part) == receipt(folder, "no-runtime-after-" + part),
                "missing runtime altered " + part)
    require(receipt(folder, "move")["base"] == selected and receipt(folder, "rollback")["base"] == moved
            and receipt(folder, "rollback")["root"] == original, "wrong move or rollback")
    tests = ["example.org/releases/cmd/batch::TestBatches", "example.org/releases/cmd/batch::TestEntryInventory",
             "example.org/releases/gate::TestWorker"]
    require(report["tests"] == tests, "test inventory")
    for tag in ("draft", "adopt", "move", "forced", "warm"):
        doc = receipt(folder, tag)
        result = doc["verification"] if tag in ("adopt", "move") else doc
        root, required = selected, tests
        if tag in ("move", "forced", "warm"):
            root = moved
            required = [name.replace("/gate::", "/" + LAYOUTS[1] + "::") for name in tests]
        require(result["root"] == root and result["scope"] == ["."] and not result["reused"]
                and sorted(result["required"]) == sorted(result["ran"]) == sorted(result["passed"]) == required,
                tag)


def check(root, tool, tool_sha):
    out = {}
    for language in PACKAGES:
        folder = root / language
        report = read(folder / "result.json")
        require(report["ok"] is True and report["language"] == language and report["be"] == tool_sha
                == receipt(folder, "identity")["sha256"] and report["adapter"] == fingerprint(inventory(HERE)),
                f"{language}: wrong adapter or executable")
        before = report["baseline"]
        require(digest(folder / "returned.bubble") == digest(folder / "original.bubble") == report["restored"]
                and read(folder / "original.bubble")["root"] == before == receipt(folder, "returned-files")["root"]
                and receipt(folder, "publish")["root"] == before, "release or rollback mismatch")
        selected = snapshot(tool, folder / "selected.bubble", report["candidate"])
        moved = snapshot(tool, folder / "moved.bubble", report["moved"])
        require(digest(folder / "moved.bubble") == report["snapshot"] and selected["root"] != moved["root"]
                and selected["sources"][report["pin"]] == moved["sources"][report["pin"]]
                and receipt(folder, "adopt")["root"] == selected["root"]
                and receipt(folder, "move")["root"] == moved["root"], "wrong candidate or move")
        require("approved runtime missing" in receipt(folder, "no-runtime", False)["error"]
                and len(report["workers"]) == 2, "missing runtime test")
        lifecycle(folder, report)
        for args in zip((selected, moved), LAYOUTS, ("native", "relocated"), report["workers"]):
            verify_delivery(folder, report, args[0], language, *args[1:])
        rejected(folder, report, language)
        out[language] = dict(pin=report["pin"], cases=len(report["native"]["rows"]),
                             refusals=len(report["refusals"]), restored=report["restored"])
    return out
