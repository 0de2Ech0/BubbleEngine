"""Exercise a checked Python version of south.Rate in a fresh, trusted local project."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess

from boundary import ROOT, digest, prepare, require, save
from probe import mapping, observe

EXE = ".exe" if os.name == "nt" else ""
DEADLINE = ["--timeout", "3m"]


def checkout_files(folder):
    result = {}
    for path in sorted(folder.rglob("*")):
        if ".bubble" in path.relative_to(folder).parts:
            continue
        require(not path.is_symlink(), f"unexpected link {path}")
        if path.is_file():
            result[path.relative_to(folder).as_posix()] = digest(path)
    return result


def positions(view):
    return {p["slot"]: p["ref"] for p in view["positions"]}


def checked(report, root, scope):
    require(report["root"] == root and report["scope"] == scope and report["mode"] == "all",
            "wrong verification target")
    required = set(report["required"] or [])
    require(required and required == set(report["ran"] or []) == set(report["passed"] or [])
            and not report["reused"] and not report["failed"] and not report["blocked"]
            and (scope != ["."] or not report["notRun"]),
            "expected fresh, complete verification")
    return sorted(required)


class Trial:
    def __init__(self, out, tool=None):
        self.out = out
        self.project = out / "market"
        self.logs = out / "logs"
        self.project.mkdir()
        self.logs.mkdir()
        self.env = dict(os.environ, GOENV="off", GOWORK="off", GOFLAGS="", GOAMD64="v1",
                        GOTOOLCHAIN="local", CGO_ENABLED="0", GOPROXY="off", GOSUMDB="off",
                        GOTELEMETRY="off")
        self.env.pop("BE_IDENTITY", None)
        self.env.pop("GOCOVERDIR", None)
        self.be = tool or out / ("be" + EXE)
        if not tool:
            self.call("build-be", ROOT / "engine", "go", "build", "-trimpath", "-buildvcs=false",
                      "-mod=readonly", "-o", self.be, "./cmd/be")
        self.version = self.cli("tool", "version")
        require(self.version["sha256"] == digest(self.be), "different BE on disk")

    def call(self, name, cwd, *args, expect=0, **env):
        command = list(map(str, args))
        prefix = self.logs / name
        with prefix.with_suffix(".out").open("xb") as stdout, prefix.with_suffix(".err").open("xb") as stderr:
            proc = subprocess.run(command, cwd=cwd, env=self.env | env, stdout=stdout,
                                  stderr=stderr, timeout=360)
        with (self.out / "commands.jsonl").open("a", encoding="utf-8") as log:
            log.write(json.dumps(dict(name=name, cwd=str(cwd), argv=command,
                                      overrides=env, exit=proc.returncode, expected=expect)) + "\n")
        data = prefix.with_suffix(".out").read_bytes()
        if proc.returncode != expect:
            detail = prefix.with_suffix(".err").read_bytes() + data
            raise RuntimeError(f"{name} exited {proc.returncode}, see {prefix}.out and .err\n"
                               + detail.decode(errors="replace")[-1600:])
        return data

    def cli(self, name, *args, project=None, refuse=False, **env):
        raw = self.call(name, project or self.project, self.be, *args, expect=3 if refuse else 0, **env)
        receipt = json.loads(raw)
        require(receipt["schema"] == 1 and receipt["ok"] is (not refuse), f"invalid receipt {name}")
        return receipt if refuse else receipt["data"]

    def state(self, name, project=None):
        path = project or self.project
        status = self.cli(name, "status", "--files", project=path)
        require(not any(status["files"].values()), f"unexpected draft at {name}")
        return {"status": status, "files": checkout_files(path),
                "history": self.cli(name + "-history", "history", project=path),
                "releases": self.cli(name + "-releases", "releases", project=path)["versions"]}

    def export(self, name, project, view, **env):
        target = self.out / name
        self.cli(name + "-export", "export", target, project=project, **env)
        expect = {path: row["sha256"] for path, row in view["files"].items()}
        require(checkout_files(target) == expect == checkout_files(project), f"drift in {name} export")
        self.call(name + "-build", target, "go", "build", "-o", os.devnull, "./...", **env)
        self.call(name + "-vet", target, "go", "vet", "./...", **env)
        self.call(name + "-test", target, "go", "test", "-count=1", "./...", **env)
        app = self.out / (name + "-shop" + EXE)
        self.call(name + "-app", target, "go", "build", "-trimpath", "-buildvcs=false",
                  "-o", app, "./cmd/shop", **env)
        output = self.call(name + "-orders", self.out, app, **env)
        require(checkout_files(target) == expect, f"native commands modified {name}")
        return output

    def go_only(self):
        # Restrict only this child process. Do not uninstall anything or alter
        # the user's PATH. A normal Go SDK does not ship a Python interpreter.
        driver = shutil.which("go", path=self.env["PATH"])
        require(driver, "missing Go SDK")
        path = str(Path(driver).resolve().parent)
        require(not shutil.which("python.exe" if EXE else "python3", path=path), "expected a Go-only SDK bin")
        return {"PATH": path}


def preview(result, base, candidate, selected, slot="south"):
    require(result["preview"] and result["base"] == result["root"] == base
            and result["candidate"] == candidate and result["selections"] == {slot: selected}
            and {c["slot"] for c in result["changes"]} == {".", "south"}
            and all(w["name"] == "market_doc.md" or w["name"].startswith("south/") for w in result["writes"] or [])
            and not any(result.get(k) for k in ("blocked", "lost", "withdrawals", "withdrawDigest")),
            "unexpected selection, withdrawal or blocker")


def publish(run, before):
    initial = run.state("initial")
    base = before["root"]
    opts = ["south", "--from", run.out / "spec/python.json", *DEADLINE]
    draft = run.cli("draft", "test", "--draft", *opts, "--force")
    target = draft["root"]
    consumer_tests = checked(draft, target, ["."])
    plan = run.cli("publish-preview", "publish", *opts, "--preview")
    new = plan["ref"]
    preview(plan, base, target, new)
    require(new != positions(before)["south"] and new.startswith("carrier@") and len(new.split("@")[1]) == 64,
            "expected another full version of carrier")
    require(any(c["slot"] == "south" and c["kind"] == "capability" and "counter" in c["callers"]
                for c in plan["publicChanges"]), "missing process capability disclosure")
    require(run.state("after-preview") == initial, "preview changed selection or history")
    release = run.cli("publish", "publish", *opts, "--force")
    require(release["root"] == base and release["selections"] == {"south": new}
            and release["candidate"] == target, "publication changed the selection or candidate")
    local = checked(release["verification"], target, ["south"])
    require(set(consumer_tests) - set(local) == set(release["verification"]["notRun"] or []),
            "publication hid a consumer obligation")
    saved = run.state("released")
    require(initial["files"] == saved["files"] and saved["status"]["root"] == base and
            saved["status"]["operations"] == initial["status"]["operations"] + 1, "publication moved checkout")
    return new, target, consumer_tests, saved


def adopt(run, before, new, target, tests, saved):
    option = "south=" + new
    plan = run.cli("adopt-preview", "adopt", option, "--preview")
    preview(plan, before["root"], target, new)
    # Exercise ordinary admission after the successful forced draft and
    # publication. A warm receipt must not hide the missing runtime.
    refusal = run.cli("no-python", "adopt", option, *DEADLINE, refuse=True, **run.go_only())
    failed = refusal["data"]["verification"]
    require(failed["root"] == target and "example.org/rates/south::TestInterpreter" in failed["failed"]
            and "python runtime" in refusal["error"] and run.state("refused") == saved,
            "missing interpreter did not leave the old selection intact")
    result = run.cli("adopt", "adopt", option, "--force", *DEADLINE)
    require(result["root"] == target and result["selections"] == {"south": new}, "wrong installed candidate")
    require(checked(result["verification"], target, ["."]) == tests, "lost adoption obligations")
    forced = run.cli("installed-test", "test", "--force", *DEADLINE)
    require(checked(forced, target, ["."]) == tests, "installed root gave different obligations")
    after = run.cli("after", "view")
    require(after["root"] == target and positions(after) == {**positions(before), ".": target, "south": new},
            "a sibling, observer or consumer changed")
    owner = before["assets"][before["root"]]
    slots = [dict(s, ref=new) if s["id"] == "south" else s for s in owner["slots"]]
    require(after["assets"][target] == dict(owner, slots=slots), "caller wiring or policy changed")
    old, current = (view["surfaces"]["south"] for view in (before, after))
    require(current["ports"]["Rate"] == old["ports"]["Rate"], "signature or failure contract changed")
    require(old["declared"] == "read" and current["declared"] == "unknown",
            "expected explicit change of capability")
    return after


def restore_dual_root(run, copy, before, selected, old, env):
    # Adding Express makes the original carrier incompatible at this site.
    # Keep this refusal visible. Only this isolated two-entry fixture has
    # a known, unchanged caller and a reviewed complete pre-upgrade snapshot.
    prior = run.state("dual-installed", copy)
    for name, flags in [("site-preview", ["--preview"]), ("site-adopt", ["--force"])]:
        refusal = run.cli(name, "adopt", "south=" + old, *flags, *DEADLINE,
                          refuse=True, project=copy, **env)
        require("south.Express: missing port" in refusal["error"]
                and run.state(name + "-refused", copy) == prior, "expected incompatible site rollback")
    # Opening the new snapshot brought in its reachable objects only.
    # Publish the original root locally, without switching to it yet.
    opts = [".", "--snapshot", run.out / "before.bubble", *DEADLINE]
    original = before["root"]
    plan = run.cli("old-root-preview", "publish", *opts, "--preview", project=copy, **env)
    preview(plan, selected, original, original, ".")
    pub = run.cli("old-root-publish", "publish", *opts, "--force", project=copy, **env)
    checked(pub["verification"], original, ["."])
    require(pub["ref"] == original and pub["root"] == selected and checkout_files(copy) == prior["files"],
            "publishing the old root changed selection or files")


def rollback(run, before, release, baseline, tests, dual):
    copy = run.out / "rollback"
    copy.mkdir()
    run.cli("reopen", "open", release, project=copy)
    run.cli("reopened-snapshot", "snapshot", run.out / "reopened.bubble", project=copy)
    require(digest(release) == digest(run.out / "reopened.bubble"), "reopened snapshot changed")
    require(checkout_files(copy) == checkout_files(run.out / "python-export"), "reopened checkout differs")
    old = positions(before)["south"]
    selected = run.cli("reopened-state", "status", project=copy)["root"]
    ordinary = run.cli("reopened-test", "test", *DEADLINE, project=copy)
    require(checked(ordinary, selected, ["."]) == tests, "different checks after reopen")
    # The original carrier is still reachable through north in this snapshot.
    env = run.go_only()
    slot, ref = "south", old
    if dual:
        restore_dual_root(run, copy, before, selected, old, env)
        slot, ref = ".", before["root"]
    option = f"{slot}={ref}"
    plan = run.cli("rollback-preview", "adopt", option, "--preview", project=copy, **env)
    preview(plan, selected, before["root"], ref, slot)
    removed = [(c["slot"], c["port"]) for c in plan["publicChanges"] if c["kind"] == "removed"]
    require(removed == ([("south", "Express")] if dual else []), "unexpected port removal")
    result = run.cli("rollback-adopt", "adopt", option, "--force", *DEADLINE, project=copy, **env)
    require(result["root"] == before["root"], "unexpected rollback root")
    forced = run.cli("rollback-test", "test", "--force", *DEADLINE, project=copy, **env)
    require(checked(result["verification"], before["root"], ["."]) ==
            checked(forced, before["root"], ["."]), "different checks after rollback")
    reverted = run.cli("rollback-view", "view", project=copy, **env)
    require(positions(reverted) == positions(before), "rollback changed another site")
    run.cli("rollback-snapshot", "snapshot", run.out / "back.bubble", project=copy, **env)
    require(digest(run.out / "back.bubble") == digest(run.out / "before.bubble"), "rollback snapshot drift")
    require(run.export("go-restored", copy, reverted, **env) == baseline, "caller changed after rollback")
    require(checkout_files(run.out / "go-restored") == checkout_files(run.out / "go-before"),
            "rollback files differ")
    return reverted["root"]


def exercise(run, dual):
    inputs = prepare(run, dual)
    inputs["go"] = json.loads(run.call("platform", run.out, "go", "env", "-json", "GOVERSION",
                                       "GOHOSTOS", "GOHOSTARCH", "GOOS", "GOARCH", "GOAMD64", "CGO_ENABLED"))
    save(run.out / "requirements.json", inputs)
    run.cli("init", "init", run.out / "spec/checked.json")
    before = run.cli("before", "view")
    require(positions(before)["north"] == positions(before)["south"], "expected shared initial carrier")
    run.cli("start-snapshot", "snapshot", run.out / "before.bubble")
    baseline = run.export("go-before", run.project, before, **run.go_only())
    new, target, tests, saved = publish(run, before)
    after = adopt(run, before, new, target, tests, saved)
    installed = run.state("installed")
    require(installed["status"]["root"] == target, "unexpected installed root")
    snapshot = run.out / "python.bubble"
    run.cli("snapshot", "snapshot", snapshot)
    run.cli("comparison", "view", "--before", run.out / "before.bubble", "--snapshot", snapshot,
            "--out", run.out / "comparison.json")
    require(run.export("python-export", run.project, after) == baseline, "mixed order outcomes changed")
    export = run.out / "python-export"
    coverage = mapping(after, export, inputs["approved"]["python"], dual)
    save(run.out / "entrypoints.json", coverage)
    rows = observe(run, export, coverage)
    save(run.out / "observed.json", rows)
    require(checkout_files(export) == installed["files"], "probe modified delivery")
    back = rollback(run, before, snapshot, baseline, tests, dual)
    require(run.state("end") == installed, "rollback affected the original project")
    report = dict(ok=True, be=run.version, runtime=inputs["runtime"], before=positions(before),
                  selected=positions(after), restored=back, tests=tests, entries=list(rows),
                  rollback="verified prior root after site refusal" if dual else "south",
                  missingRuntime="refused", files=installed["files"], snapshot=digest(snapshot))
    save(run.out / "result.json", report)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path, help="a new directory outside the checkout")
    parser.add_argument("--dual", action="store_true", help="also generate the checked Express port")
    parser.add_argument("--be", type=Path, help="trusted matching BE, built from source if omitted")
    args = parser.parse_args()
    out = args.out.resolve()
    require(ROOT not in out.parents, "choose a new directory outside the checkout")
    out.mkdir(parents=True, exist_ok=False)
    result = exercise(Trial(out, args.be.resolve() if args.be else None), args.dual)
    print("Selected south", result["selected"]["south"])
    print("Checked", ", ".join(result["entries"]), "and restored", result["restored"], "in a separate copy")
    print(out / "result.json")


if __name__ == "__main__":
    main()
