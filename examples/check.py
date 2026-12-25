"""Offline checks for a trusted source tree. Requires Python 3.10+ and a full Go SDK."""
from pathlib import Path
import argparse
import json
import os
import platform
import sys

from demo import ROOT, be, build, digest, executable, read, require, run, save


def inventory(root):
    files = {}
    for file in sorted(root.rglob("*")):
        name = file.relative_to(root).as_posix()
        require(not file.is_symlink(), f"unexpected link {name}")
        if not file.is_dir():
            require(file.is_file(), f"unexpected special file {name}")
            files[name] = digest(file)
    return files


def compare(label, expected, actual):
    for path in sorted(expected.keys() | actual.keys()):
        require(expected.get(path) == actual.get(path), f"{label}: drift at {path}")


def engine_handoff(work, atlas):
    """Two consumers of one real provider. A snapshot has no test receipt."""
    view = work / "be-view.json"
    note = work / "compat.md"
    raw = read(view)
    guide = json.loads(run(work, atlas, view, "--at", "compat.Compatible", "--guide", note))["guide"]
    require(guide["root"] == raw["root"] and guide["evidence"]["status"] == "unknown", "snapshot passed as proof")
    site, = guide["sites"]
    require(site["declaredUsers"] == ["entry.Compatible", "model.Compatible"], "lost compatibility consumer")
    require(any(b["owner"] == "." and b["id"] == "new_need" for b in site["bindings"]), "lost consumer test")
    outcomes = [x for x in raw["architecture"] if x["at"] == "compat" and x["rule"] == "portable_choice"]
    summary = [x for x in site["architecture"] if x["id"] == "portable_choice"]
    require(len(outcomes) > 1 and all(x["owner"] == "." and x["status"] == "pass" for x in outcomes),
            "missing portability checks")
    require([x.get("part") for x in summary] == [x["part"] for x in outcomes], "lost assertion identity")
    first = note.read_text("utf8").split("**下一步**")[0]
    require(first.count("`portable_choice`") == 1, "expected one summary for this rule")
    return dict(users=site["declaredUsers"], assertions=len(summary), guide=digest(note))


def forbidden_import(tool, project, rule, slot, path, mode):
    """Check the named rule even when an import also creates a cycle or brings in os."""
    test = mode == "test"
    scratch = project / "internal" / slot / ("forbidden_test.go" if test else "forbidden.go")
    package = slot + ("_test" if test else "")
    source = f'package {package}\nimport _ "{path}"\n'.encode()
    with scratch.open("xb") as output:
        output.write(source)
    try:
        reply = json.loads(run(project, tool, "test", "--draft", slot,
                               "--add", f"{slot}:{scratch.name}", expect=3))
        rejected = reply["data"]
        expected = dict(at=slot, kind="dependency", mode=mode, path=path)
        require(not reply["ok"] and not rejected["ran"] and not rejected.get("processes") and any(
            x["owner"] == "." and x["rule"] == rule and x["at"] == slot and x["status"] == "reject"
            and json.loads(x["reason"].removeprefix("forbidden ")) == expected
            for x in rejected["architecture"]),
            f"expected the root to reject {expected} under {rule} before running tests")
        require(scratch.read_bytes() == source, f"{rule} refusal changed the draft")
        return expected
    finally:
        scratch.unlink()


def atlas_checks(work, tool, atlas, snapshot):
    """Use Atlas's own checkout port, then challenge the root in a disposable copy."""
    view = work / "atlas-view.json"
    guide = json.loads(run(work, atlas, view, "--at", "scan.Inspect"))["guide"]
    site, = guide["sites"]
    require(site["slot"] == "scan" and site["declaredUsers"] == ["entry.Inspect"], "lost Atlas checkout wire")
    project = work / "atlas-model"
    project.mkdir()
    be(tool, project, "open", snapshot)
    before = be(tool, project, "status", "--files")
    forced = be(tool, project, "test", "--force")
    warm = be(tool, project, "test")
    require(forced["root"] == warm["root"] == before["root"] == guide["root"], "Atlas selection changed")
    for field in ("scope", "environment", "required"):
        require(forced[field] == warm[field], f"Atlas verification changed {field}")
    tests = set(forced["required"] or [])
    module = "example.org/be-atlas"
    internal = module + "/internal/"
    local = {test for test in tests if test.startswith(internal + "analysis::")}
    reused = set(warm["reused"] or [])
    require(local and forced["scope"] == ["."] and not forced["reused"] and tests <= set(forced["passed"] or []),
            "incomplete Atlas run")
    require(local <= reused and not local.intersection(warm["ran"] or []),
            "Atlas analysis tests must be reusable in a whole-project run")
    require(tests <= reused | set(warm["passed"] or []), "incomplete warm Atlas run")

    # Keep the expected boundaries independent of the rules in the snapshot.
    isolated = {"os": "os", "exec": "os/exec", "paths": "path/filepath", "entry": module}
    boundaries = {
        "analysis": isolated | {"url": "net/url", "parser": "go/parser", "scan": internal + "scan",
                                "quality": internal + "quality"},
        "quality": isolated | {"scan": internal + "scan"},
        "scan": {"entry": module, "parser": "go/parser", "quality": internal + "quality"},
    }
    refusals = []
    for slot, paths in boundaries.items():
        for name, path in paths.items():
            rule = f"{slot}_no_{name}"
            for mode in ("production", "test"):
                refusals.append(forbidden_import(tool, project, rule, slot, path, mode))
                require(be(tool, project, "status", "--files") == before, f"{rule} changed the checkout or selection")
    return dict(root=before["root"], users=site["declaredUsers"], required=len(tests),
                analysisTests=len(local), analysisReused=len(local & reused), refusals=refusals)


def memory_checks(tool, project):
    """Confirm reuse and root-owned dependency rules in a disposable engine."""
    def call(*args):
        return be(tool, project, *args)

    before = call("status", "--files")
    def measured(*args):
        reply = json.loads(run(project, tool, "test", "--at", "provenance", *args))
        require(reply["schema"] == 1 and reply["ok"], "missing test receipt")
        report, obs = reply["data"], reply["observations"]
        require("observations" not in report and obs["commandMs"] >= obs["executeMs"] >= 0,
                "invalid observation envelope")
        cpu = obs.get("processCpu", [])
        require(len(cpu) == len(report["processes"] or []) and
                all(x["userUs"] >= 0 and x["systemUs"] >= 0 for x in cpu), "missing process measurement")
        return report, obs

    forced, fresh = measured("--force")
    warm, hit = measured()
    for field in ("root", "scope", "environment", "required"):
        require(forced[field] == warm[field], f"provenance verification changed {field}")
    tests = set(forced["required"] or [])
    local = {test for test in tests if "/internal/provenance::" in test}
    require(local and not forced["reused"] and tests <= set(forced["passed"] or []), "forced run incomplete")
    require(tests <= set(warm["reused"] or []) and not tests.intersection(warm["ran"] or []),
            "expected reusable in-memory tests")
    require(set(fresh["testsMs"]) == set(forced["passed"]) and
            "example.org/bubbleengine/internal/provenance" in fresh["packagesMs"],
            "fresh test timings lost their owners")
    require(not any(hit.get(key) for key in ("testsMs", "packagesMs", "processCpu")),
            "replayed evidence supplied measurements")
    quick, _ = measured("--quick", "--force")
    cached, _ = measured("--quick")
    require(quick["quick"] and not forced.get("quick") and quick["scope"] == ["provenance"] and
            set(quick["required"]) == local == set(cached["required"]) and
            set(quick["units"]) == {"example.org/bubbleengine/internal/provenance"} and
            local <= set(quick["passed"]) and local <= set(cached["reused"]) and
            tests - local <= set(quick["notRun"]), "wrong quick test scope")
    require(quick["build"] == "built" and quick["processes"][0]["arguments"][-1] == "./...",
            "a partial build cannot stand in for the full build")
    related = call("test", "--at", "compat", "--quick")
    claims = [c for c in related["claims"] if c["owner"] == "." and c["position"] == "compat"]
    owners = [u["slot"] for u in related["units"].values()]
    require(len(claims) == 5 and all(c["result"] in ("pass", "reused") for c in claims) and
            any(k.endswith("::TestVerifierExamples") for k in related["required"]) and
            all(any(x.startswith("@" + name + "@") for x in owners) for name in ("transitions", "acceptance")),
            "lost an attached engine check or observation")
    internal = "example.org/bubbleengine/internal/"
    refusals = {}
    for rule, slot, path, mode in [
        ("memory_only", "provenance", "os", "production"),
        ("no_toolchain", "provenance", "os/exec", "production"),
        ("without_store", "provenance", internal + "store", "production"),
        ("without_transfer", "provenance", internal + "transfer", "production"),
        ("memory_tests", "provenance", internal + "store", "test"),
        ("storage_direction", "store", internal + "transfer", "production"),
    ]:
        refusals[rule] = forbidden_import(tool, project, rule, slot, path, mode)
        require(call("status", "--files") == before, f"{rule} refusal changed the checkout or selection")
    return dict(root=before["root"], packageTests=len(local), otherChecks=len(tests - local),
                forced=len(tests), reused=len(tests), refusals=refusals)


def template_files(engine):
    result = {}
    for key, sha in inventory(engine / "internal/shiptemplate/sample").items():
        name = key.removesuffix(".src")
        require(name not in result, f"two inputs for {name}")
        result[name] = sha
    require("bubble.json" in result, "missing shipping recipe")
    return result


def template_cycle(work, tool, project, root):
    """Edit only the template in a disposable engine workspace."""
    def call(*args):
        return be(tool, project, *args)

    def select(ref):
        spec = "shiptemplate=" + ref
        trial = call("adopt", spec, "--preview")
        require(not trial.get("blocked") and not trial.get("withdrawals")
                and {c["slot"] for c in trial["changes"]} == {".", "shiptemplate"}, trial)
        require(call("adopt", spec)["root"] == trial["candidate"], "adoption mismatch")

    def observe(stage, ref):
        require(call("inspect", "entry")["ref"] == entry, "CLI selection moved")
        require(call("inspect", "shiptemplate")["ref"] == ref, f"{stage}: wrong template")
        native = work / (stage + "-engine")
        call("export", native)
        candidate = build(native, work / executable(stage))
        dest = work / (stage + "-sample")
        be(candidate, work, "example", dest)
        actual = inventory(dest)
        compare(stage, template_files(native), actual)
        return dict(template=ref, binary=digest(candidate), files=actual)

    entry = call("inspect", "entry")["ref"]
    original = call("inspect", "shiptemplate")["ref"]
    source = project / "internal/shiptemplate/sample/standard/rate.go.src"
    original_bytes = source.read_bytes()
    source.write_bytes(original_bytes + b"\n// Template selection check.\n")
    call("test", "--draft", "shiptemplate")
    trial = call("publish", "shiptemplate", "--preview")
    require(not trial.get("blocked"), trial)
    publication = call("publish", "shiptemplate")
    changed = publication["ref"]
    require(changed != original and changed == trial["ref"] and publication["root"] == root,
            "publication changed the selection or lost the draft")
    first = observe("published", original)
    compare("published", inventory(ROOT / "samples/shipping"), first["files"])
    select(changed)
    adopted = observe("adopted", changed)
    expected = first["files"] | {"standard/rate.go": digest(source)}
    require(adopted["files"] == expected != first["files"], "wrong change in selected template")
    select(original)
    restored = observe("restored", original)
    require(restored == first and call("status")["root"] == root, "rollback changed output or root")
    return dict(root=root, entry=entry, published=first, adopted=adopted, restored=restored)


def module_versions():
    """The CI toolchain comes from engine/go.mod. Keep all shipped modules on it."""
    paths = [ROOT / "engine/go.mod", ROOT / "plugins/atlas/go.mod", ROOT / "plugins/guard/go.mod"]
    paths.extend(sorted((ROOT / "samples").rglob("go.mod")))
    versions = {}
    for path in paths:
        name = path.relative_to(ROOT).as_posix()
        info = json.loads(run(ROOT, "go", "mod", "edit", "-json", path))
        require(info.get("Go") and not info.get("Toolchain"), f"{name}: expected one go directive, no toolchain override")
        versions[name] = info["Go"]
        require(info["Go"] == versions["engine/go.mod"],
                f"{name}: go {info['Go']} differs from engine/go.mod ({versions['engine/go.mod']})")
    return versions


def checks(work, result, cycle):
    bins = work / "bin"
    bins.mkdir()
    result["go"] = run(ROOT, "go", "version")
    result["step"] = "Go module versions"
    result["modules"] = module_versions()
    result["commit"] = None
    if (ROOT / ".git").exists():
        try:
            result["commit"] = run(ROOT, "git", "rev-parse", "HEAD")
        except FileNotFoundError:
            pass
    programs, snapshots = {}, {}
    for name, folder, stem, target in [
        ("be", "engine", "engine-0.6", "./cmd/be"),
        ("atlas", "plugins/atlas", "atlas", "."),
        ("guard", "plugins/guard", "guard", "."),
    ]:
        result["step"] = "native " + name
        src = ROOT / folder
        exe = programs[name] = build(src, bins / executable(name), target)
        result["tools"][name] = json.loads(run(work, exe, "version" if name == "be" else "--version"))
        # A single main package otherwise writes a binary into the checkout.
        run(src, "go", "build", "-o", os.devnull, "./...")
        run(src, "go", "vet", "./...")
        run(src, "go", "test", "-count=1", "./...")
        snapshots[name] = (ROOT / "roots" / (stem + ".bubble"), src)

    tool = programs["be"]
    for name, (snapshot, src) in snapshots.items():
        result["step"] = "snapshot " + name
        view = work / (name + "-view.json")
        check = work / (name + "-checkout.json")
        be(tool, work, "view", "--snapshot", snapshot, "--out", view)
        run(work, programs["atlas"], view, "--checkout", src, "--json", check)
        c = read(check)["checkout"]
        require(c["matched"] == c["total"] > 0 and not any(c[k] for k in ("extra", "special", "drift")), c)
        result["snapshots"][name] = {"root": read(view)["root"], "matched": c["matched"]}

    result["step"] = "engine handoff"
    result["handoff"] = engine_handoff(work, programs["atlas"])
    result["step"] = "Atlas checkout wire and analysis boundaries"
    result["atlas"] = atlas_checks(work, tool, programs["atlas"], snapshots["atlas"][0])
    result["step"] = "shipping"
    expected = template_files(ROOT / "engine")
    compare("samples/shipping", expected, inventory(ROOT / "samples/shipping"))
    be(tool, work, "example", "sample")
    compare("be example", expected, inventory(work / "sample"))
    result["template"] = expected
    result["step"] = "first change"
    print(run(ROOT, "go", "test", "-count=1", "-v", "examples/first_test.go"))
    result["step"] = "settlement"
    shop = work / "settlement"
    shop.mkdir()
    be(tool, shop, "init", ROOT / "samples/reports/settle.json")
    native = work / "native"
    be(tool, shop, "export", native)
    output = run(native, "go", "test", "-count=1", "-v", "./...")
    require("--- PASS: TestSettlementCreatesOneNewStatement " in output, output)
    result["step"] = "refunds"
    run(ROOT, sys.executable, "-B", ROOT / "examples/demo.py", "shop", work / "refund", "--bin", bins)
    require(read(work / "refund/result.json")["pluginsRemoved"], "plugin copies still present")
    result["step"] = "offline exchange"
    run(ROOT, sys.executable, "-B", ROOT / "examples/exchange.py", work / "exchange", "--be", tool)
    result["exchange"] = read(work / "exchange/result.json")
    require(result["exchange"]["ok"], "incomplete exchange")
    result["step"] = "open engine"
    project = work / "model"
    project.mkdir()
    root = be(tool, project, "open", snapshots["be"][0])["root"]
    require(root == result["snapshots"]["be"]["root"], "opened the wrong engine root")
    if cycle:
        result["step"] = "template selection"
        result["cycle"] = template_cycle(work, tool, project, root)
    result["step"] = "in-memory provenance"
    result["provenance"] = memory_checks(tool, project)
    result.update(step="done", ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, help="a new directory outside the checkout")
    parser.add_argument("--template-cycle", action="store_true", help="also rebuild and roll back the template")
    opts = parser.parse_args()
    work = opts.directory.resolve()
    require(not work.is_relative_to(ROOT), "choose an unused path outside the checkout")
    work.mkdir()
    result = dict(ok=False, platform=platform.platform(), tools={}, snapshots={}, step="environment")
    try:
        checks(work, result, opts.template_cycle)
    except Exception as exc:
        result["failure"] = str(exc)
        raise
    finally:
        print(save(work / "summary.json", result))


if __name__ == "__main__":
    main()
