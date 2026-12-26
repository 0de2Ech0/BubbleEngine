"""Replace the release gate, change its placement, deliver and roll back offline."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess

from rejections import refusals
from layout import customer, inputs, reviewed_inputs, save
from native import HERE, LAYOUTS, PACKAGES, digest, fingerprint, inventory, prepare, require


class Trial:
    def __init__(self, out, tool, language):
        self.out, self.tool, self.language = out, tool, language
        self.app = out / "library"
        self.spec = out / "spec"
        self.logs = out / "logs"
        self.app.mkdir()
        self.logs.mkdir()
        self.env = dict(os.environ, GOWORK="off", GOTOOLCHAIN="local", GOENV="off", GOFLAGS="",
                        GOPROXY="off", GOSUMDB="off", GOTELEMETRY="off", CGO_ENABLED="0")
        for key in ("BE_IDENTITY", "GOCOVERDIR"):
            self.env.pop(key, None)
        self.original_path = self.env["PATH"]
        self.adapter = fingerprint(inventory(HERE))
        self.version = self.be("identity", "version")
        require(self.version["sha256"] == digest(tool), "BE executable mismatch")

    def runtime(self, layout):
        return self.out / ("nested" if layout == LAYOUTS[1] else "first")

    def use(self, layout):
        self.env["PATH"] = str(self.runtime(layout)) + os.pathsep + self.original_path

    def call(self, tag, cwd, *args, expected=0):
        proc = subprocess.run(args, cwd=cwd, env=self.env, timeout=240, capture_output=True)
        with (self.out / "commands.jsonl").open("a", encoding="utf8") as stream:
            stream.write(json.dumps(dict(tag=tag, cwd=str(cwd), args=list(map(str, args)),
                                         status=proc.returncode, expected=expected)) + "\n")
        for kind, raw in (("out", proc.stdout), ("err", proc.stderr)):
            with (self.logs / (tag + "." + kind)).open("xb") as stream:
                stream.write(raw)
        require(proc.returncode == expected, tag + "\n" + (proc.stdout + proc.stderr).decode(errors="replace")[-1100:])
        return proc.stdout

    def be(self, tag, *args, repo=None, reject=False):
        raw = self.call(tag, repo or self.app, self.tool, *args, expected=3 if reject else 0)
        doc = json.loads(raw)
        require(doc["schema"] == 1 and doc["ok"] is (not reject), tag)
        return doc if reject else doc["data"]

    def state(self, tag, repo=None):
        repo = repo or self.app
        status = self.be(tag + "-files", "status", "--files", repo=repo)
        require(not any(status["files"].values()), tag)
        return dict(status=status, history=self.be(tag + "-history", "history", repo=repo),
                    versions=self.be(tag + "-versions", "releases", repo=repo),
                    files={k: v for k, v in inventory(repo).items() if not k.startswith(".bubble/")})

    def snapshot(self, tag, ref):
        file = self.out / (tag + ".bubble")
        self.be(tag + "-snapshot", "snapshot", file)
        require(json.loads(file.read_bytes())["root"] == ref, tag)
        return file

    def install(self, cache):
        assets = inputs(self.spec, self.language)
        reviewed_inputs(self.spec, self.language)
        workers = [prepare(assets, self.language, layout, self.runtime(layout), cache) for layout in LAYOUTS]
        require(workers[0]["entry"] != workers[1]["entry"] and workers[0]["lock"] == workers[1]["lock"],
                "missing physical import projection or lock drift")
        customer(self.spec, self.language, workers)
        self.use(LAYOUTS[0])
        return workers


def checks(report, root):
    tests = set(report["required"] or [])
    require(report["root"] == root and report["scope"] == ["."] and report["mode"] == "all"
            and tests == set(report["passed"] or []) == set(report["ran"] or [])
            and not any(report[k] for k in ["notRun", "failed", "blocked", "reused", "skipped"])
            and {"TestEntryInventory", "TestBatches", "TestWorker"} <= {t.split("::")[-1] for t in tests},
            "expected complete checks without reusing process results")
    return sorted(tests)


def delivery(t, tag, view, project):
    dest = t.out / tag
    t.be(tag + "-export", "export", dest, repo=project)
    original = inventory(dest)
    require(original == {name: item["sha256"] for name, item in view["files"].items()}, "export drift")
    app = t.out / (tag + "-batch" + (".exe" if os.name == "nt" else ""))
    t.call(tag + "-build", dest, "go", "build", "-trimpath", "-buildvcs=false", "-o", app, "./cmd/batch")
    t.call(tag + "-vet", dest, "go", "vet", "./...")
    log = t.call(tag + "-tests", dest, "go", "test", "-v", "-count=1", "./...").decode("utf8")
    rows = re.findall(r"batch/1 result (\w+) (\d+) (\d+)", log)
    cases = json.loads((HERE / "consumer/testdata/batches.json").read_bytes())
    require(rows == [(x["outcome"], str(x["count"]), str(x["calls"])) for x in cases], "batch outcomes")
    require(t.call(tag + "-run", t.out, app).strip() == b"2 old" and original == inventory(dest),
            "standalone delivery changed or lost the partial result")
    return dict(tree=fingerprint(original), rows=rows, executable=digest(app))


def move(t, installed, pin):
    layout = LAYOUTS[1]
    plan = t.out / "move.json"
    t.be("plan", "plan", "--move", "gate=" + layout, "--out", plan)
    proposal = t.be("preview", "change", plan, "--preview")
    require(not any(proposal.get(k) for k in ["blocked", "withdrawals", "lost"]), "unexpected withdrawal")
    t.use(layout)
    moved = t.be("move", "change", plan, "--confirm", proposal["digest"])
    now = t.be("moved", "view")
    refs = lambda v: {x["slot"]: x["ref"] for x in v["positions"] if x["slot"] != "."}
    require(moved["root"] == now["root"] == proposal["candidate"] and moved["root"] != installed["root"]
            and refs(now) == refs(installed) and refs(now)["gate"] == pin
            and now["sources"][pin] == installed["sources"][pin], "placement changed the gate")
    require((t.app / layout / "gate_doc.md").is_file() and not (t.app / "gate/check.go").exists(),
            "checkout placement")
    return now


def exercise(t, cache):
    workers = t.install(cache)
    baseline = t.be("init", "init", t.spec / "baseline.json")["root"]
    original = t.state("initial")
    negative = refusals(t)
    before = t.snapshot("original", baseline)
    flags = ["gate", "--from", t.spec / "candidate.json"]
    draft = t.be("draft", "test", "--draft", *flags, "--force")
    target = draft["root"]
    tests = checks(draft, target)
    review = t.be("release-preview", "publish", *flags, "--preview")
    require(review["candidate"] == target and t.state("after-preview") == original, "preview changed library")
    released = t.be("publish", "publish", *flags, "--force")
    pin = released["ref"]
    require(pin == review["ref"] and released["root"] == baseline and released["candidate"] == target,
            "wrong publication")
    saved = t.state("published")
    require(saved["files"] == original["files"] and saved["status"]["root"] == baseline, "premature adoption")
    choice = "gate=" + pin
    require(t.be("adopt-preview", "adopt", choice, "--preview")["candidate"] == target, "adoption drift")
    t.env["PATH"] = t.original_path
    missing = t.be("no-runtime", "adopt", choice, reject=True)
    require("approved runtime missing" in missing["error"] and saved == t.state("no-runtime-after"),
            "missing worker was accepted or had side effects")
    t.use(LAYOUTS[0])
    installed = t.be("adopt", "adopt", choice, "--force")
    require(installed["root"] == target and checks(installed["verification"], target) == tests, "installed scope")
    selected = t.be("view", "view")
    require(selected["surfaces"]["gate"]["declared"] == "unknown" and any(
        x["need"] == "unknown" and x["at"] == "gate" for x in selected["facts"] if x["kind"] == "effect"),
        "process lost capability declaration")
    t.snapshot("selected", target)
    first = delivery(t, "native", selected, t.app)
    moved = move(t, selected, pin)
    snap = t.snapshot("moved", moved["root"])
    copy = t.out / "reopened"
    copy.mkdir()
    t.be("open", "open", snap, repo=copy)
    relocated = sorted(x.replace("/gate::", "/" + LAYOUTS[1] + "::") for x in tests)
    require(checks(t.be("forced", "test", "--force", repo=copy), moved["root"]) == relocated, "reopen")
    require(checks(t.be("warm", "test", repo=copy), moved["root"]) == relocated, "warm check")
    nested = delivery(t, "relocated", moved, copy)
    t.env["PATH"] = t.original_path
    prior = ".=" + baseline
    require(t.be("rollback-preview", "adopt", prior, "--preview")["candidate"] == baseline, "rollback preview")
    t.be("rollback", "adopt", prior, "--force")
    after = t.snapshot("returned", baseline)
    require(digest(before) == digest(after) and t.state("returned")["files"] == original["files"], "rollback")
    require(t.adapter == fingerprint(inventory(HERE)) and digest(t.tool) == t.version["sha256"],
            "adapter or BE changed during the trial")
    return dict(ok=True, language=t.language, workers=workers, be=t.version["sha256"], tests=tests,
                baseline=baseline, candidate=target, pin=pin, moved=moved["root"], snapshot=digest(snap),
                refusals=negative, native=first, relocated=nested, restored=digest(before), adapter=t.adapter,
                consumer=digest(t.spec / "consumer/approved.json"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("--be", type=Path, required=True)
    parser.add_argument("--cache", type=Path, required=True)
    parser.add_argument("--language", choices=PACKAGES)
    args = parser.parse_args()
    out = args.output.resolve()
    require(not out.is_relative_to(HERE.parents[2]), "choose a new directory outside the source tree")
    out.mkdir()
    for language in ([args.language] if args.language else PACKAGES):
        folder = out / language
        folder.mkdir()
        trial = Trial(folder, args.be.resolve(), language)
        report = exercise(trial, args.cache.resolve())
        save(folder / "result.json", report)
        print(language, report["pin"], "passed", flush=True)


if __name__ == "__main__":
    main()
