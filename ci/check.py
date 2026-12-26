"""Offline checks for a trusted source tree. Requires Python 3.10+ and a full Go SDK."""
from pathlib import Path
import argparse
import json
import os
import platform
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "examples/scripts"))
from demo import ROOT, be, build, digest, executable, read, require, run, save
from diagnostics import diagnostic_checks
from fixed_vendor import fixed_checks


def engine_handoff(work, atlas):
    """Two consumers of one real provider. A snapshot has no test receipt."""
    view = work / "be-view.json"
    note = work / "compat.md"
    raw = read(view)
    sites = {}
    for slot, peer, user in [
        ("selection/compat", "command/compat", "selection/model.Compatible"),
        ("command/compat", "selection/compat", "command/entry.Compatible"),
    ]:
        output = note if slot == "selection/compat" else work / "command-compat.md"
        guide = json.loads(run(work, atlas, view, "--at", slot + ".Compatible", "--guide", output))["guide"]
        require(guide["root"] == raw["root"] and guide["evidence"]["status"] == "unknown",
                "snapshot passed as proof")
        site, = guide["sites"]
        require(site["slot"] == slot and site["sameVersion"] == [peer] and site["declaredUsers"] == [user],
                "lost compatibility consumer or confused the two positions")
        sites[slot] = site
    site = sites["selection/compat"]
    require(site["ref"] == sites["command/compat"]["ref"], "compatibility versions diverged")
    require(any(b["owner"] == "." and b["id"] == "new_need" for b in site["bindings"]), "lost consumer test")
    outcomes = [x for x in raw["architecture"] if x["at"] == "selection/compat" and x["rule"] == "portable_choice"]
    summary = [x for x in site["architecture"] if x["id"] == "portable_choice"]
    require(len(outcomes) > 1 and all(x["owner"] == "." and x["status"] == "pass" for x in outcomes),
            "missing portability checks")
    require([x.get("part") for x in summary] == [x["part"] for x in outcomes], "lost assertion identity")
    first = note.read_text("utf8").split("**下一步**")[0]
    require(first.count("`portable_choice`") == 1, "expected one summary for this rule")
    return dict(users=[x["declaredUsers"][0] for x in sites.values()], assertions=len(summary), guide=digest(note))


def forbidden_import(tool, project, rule, slot, path, mode, owner="."):
    """Check the named rule even when an import also creates a cycle or brings in os."""
    test = mode == "test"
    directory = {"verification/events": "internal/verify/events", "verification/verify": "internal/verify",
                 "command/compat": "cmd/be/internal/compat", "command/bed": "cmd/be/internal/bed"}
    leaf = slot.split("/")[-1]
    scratch = project / directory.get(slot, "internal/" + slot) / ("forbidden_test.go" if test else "forbidden.go")
    package = leaf + ("_test" if test else "")
    source = f'package {package}\nimport _ "{path}"\n'.encode()
    with scratch.open("xb") as output:
        output.write(source)
    try:
        reply = json.loads(run(project, tool, "test", "--draft", slot,
                               "--add", f"{slot}:{scratch.name}", expect=3))
        rejected = reply["data"]
        expected = dict(at=slot, kind="dependency", mode=mode, path=path)
        require(not reply["ok"] and not rejected["ran"] and not rejected.get("processes") and any(
            x["owner"] == owner and x["rule"] == rule and x["at"] == slot and x["status"] == "reject"
            and json.loads(x["reason"].removeprefix("forbidden ")) == expected
            for x in rejected["architecture"]),
            f"expected {owner} to reject {expected} under {rule} before running tests")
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


def clean_checks(work, tool, clean, snapshot):
    """Guard position identities, source attribution and execution-only observations."""
    view = work / "clean-view.json"
    raw = read(view)
    positions = {p["slot"]: p["ref"] for p in raw["positions"]}
    atlas = {p["slot"]: p["ref"] for p in read(work / "atlas-view.json")["positions"]}
    require(positions["quality"] == atlas["quality"], "Atlas and Clean use different measurement versions")
    require(any(f["kind"] == "wire" and f["at"] == "entry" and f["port"] == "Inspect"
                and f["to"] == "scan" and f["provider"] == "Inspect" for f in raw["facts"]),
            "Clean lost its checkout wire")
    project = work / "clean-model"
    project.mkdir()
    be(tool, project, "open", snapshot)
    before = be(tool, project, "status", "--files")
    require(before["root"] == raw["root"], "wrong Clean root")
    module = "example.org/be-clean"
    internal = module + "/internal/"
    checks = {}
    for tag, options in [("forced", ["--force"]), ("warm", [])]:
        receipt = work / f"clean-{tag}.json"
        evidence = be(tool, project, "test", *options, receipt=receipt)
        checks[tag] = evidence
        note = work / f"clean-{tag}.md"
        report = json.loads(run(work, clean, view, "--checkout", ROOT / "plugins/clean",
                                "--receipt", receipt, "--md", note, "--json", "-"))
        require(report["advisory"] and report["root"] == raw["root"] and note.stat().st_size > 0,
                "Clean lost report identity")
        require(report["checkout"]["matched"] == len(raw["files"]) and not report["checkout"]["drift"],
                "Clean inspected a different tree")
        cost = report["cost"]
        observed = read(receipt).get("observations", {}).get("testsMs", {})
        measured = {x["id"]: x["ms"] for x in cost["tests"] or []}
        require(cost["ok"] and measured == {k: v for k, v in observed.items() if k in evidence["ran"]}
                and not set(measured).intersection(evidence["reused"] or []), "replayed or missing timings")
    forced, warm = checks["forced"], checks["warm"]
    local = {t for t in forced["required"] if t.startswith(internal + "review::")}
    require(local and not forced["reused"] and forced["required"] == warm["required"]
            and local <= set(warm["reused"] or []) and not local.intersection(warm["ran"] or [])
            and set(forced["passed"]) == set(warm["passed"]) | set(warm["reused"]), "lost Clean review checks")
    # The engine uses the same compatibility version at two distinct sites.
    engine = work / "be-view.json"
    partial = json.loads(run(work, clean, engine, "--at", "selection/compat"))
    site, = partial["positions"]
    require(site["sameVersion"] == ["command/compat"] and "selection/model" in site["callers"]
            and "cost" not in partial and "checkout" not in partial, "inferred evidence from a snapshot")
    run(work, clean, engine, "--receipt", receipt, expect=2)
    run(work, clean, view, "--json", note, expect=2)
    isolated = {"os": "os", "exec": "os/exec", "paths": "path/filepath", "entry": module}
    boundaries = {
        "review": isolated | {"parser": "go/parser", "scan": internal + "scan", "quality": internal + "quality"},
        "quality": isolated | {"review": internal + "review", "scan": internal + "scan"},
        "scan": {"entry": module, "exec": "os/exec"},
    }
    refusals = []
    for slot, paths in boundaries.items():
        for name, path in paths.items():
            for mode in ("production", "test"):
                refusals.append(forbidden_import(tool, project, f"{slot}_no_{name}", slot, path, mode))
                require(be(tool, project, "status", "--files") == before, f"{slot} draft changed selection")
    return dict(root=raw["root"], quality=positions["quality"], reviewReused=len(local), refusals=refusals)


def memory_checks(tool, project):
    """Confirm reuse and root-owned dependency rules in a disposable engine."""
    def call(*args):
        return be(tool, project, *args)

    before = call("status", "--files")
    def measured(*args):
        reply = json.loads(run(project, tool, "test", "--at", "repository/provenance", *args))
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
    repository = "example.org/bubbleengine/internal/repository/"
    provenance = repository + "provenance"
    local = {test for test in tests if test.startswith(provenance + "::")}
    require(local and not forced["reused"] and tests <= set(forced["passed"] or []), "forced run incomplete")
    require(tests <= set(warm["reused"] or []) and not tests.intersection(warm["ran"] or []),
            "expected reusable in-memory tests")
    require(set(fresh["testsMs"]) == set(forced["passed"]) and provenance in fresh["packagesMs"],
            "fresh test timings lost their owners")
    require(not any(hit.get(key) for key in ("testsMs", "packagesMs", "processCpu")),
            "replayed evidence supplied measurements")
    quick, _ = measured("--quick", "--force")
    cached, _ = measured("--quick")
    require(quick["quick"] and not forced.get("quick") and quick["scope"] == ["repository/provenance"] and
            set(quick["required"]) == local == set(cached["required"]) and
            set(quick["units"]) == {provenance} and
            local <= set(quick["passed"]) and local <= set(cached["reused"]) and
            tests - local <= set(quick["notRun"]), "wrong quick test scope")
    require(quick["build"] == "built" and quick["processes"][0]["arguments"][-1] == "./...",
            "a partial build cannot stand in for the full build")
    related = call("test", "--at", "selection/compat", "--quick")
    claims = [c for c in related["claims"] if c["owner"] == "." and c["position"] == "selection/compat"]
    owners = [u["slot"] for u in related["units"].values()]
    require(len(claims) == 5 and all(c["result"] in ("pass", "reused") for c in claims) and
            any(k.endswith("::TestVerifierExamples") for k in related["required"]) and
            all(any(x.startswith("@" + name + "@") for x in owners) for name in ("transitions", "acceptance")),
            "lost an attached engine check or observation")
    refusals = {}
    for rule, slot, path, mode in [
        ("memory_only", "repository/provenance", "os", "production"),
        ("no_toolchain", "repository/provenance", "os/exec", "production"),
        ("without_store", "repository/provenance", repository + "store", "production"),
        ("without_transfer", "repository/provenance", repository + "transfer", "production"),
        ("memory_tests", "repository/provenance", repository + "store", "test"),
        ("storage_direction", "repository/store", repository + "transfer", "production"),
    ]:
        refusals[rule] = forbidden_import(tool, project, rule, slot, path, mode)
        require(call("status", "--files") == before, f"{rule} refusal changed the checkout or selection")
    return dict(root=before["root"], packageTests=len(local), otherChecks=len(tests - local),
                forced=len(tests), reused=len(tests), refusals=refusals)


def composition_checks(tool, project):
    before = be(tool, project, "status", "--files")
    report = be(tool, project, "test", "--at", "selection")
    owners = {u["slot"] for u in report["units"].values() if not u["slot"].startswith("@")}
    require(owners == {"selection", "selection/model", "selection/compat"}, "directory leaked into scope")
    leaf = "verification/events"
    forced = be(tool, project, "test", "--at", leaf, "--quick", "--force")
    warm = be(tool, project, "test", "--at", leaf, "--quick")
    require(forced["required"] and forced["required"] == warm["required"] and not forced["reused"]
            and set(forced["required"]) <= set(forced["passed"]) and not warm["ran"]
            and set(warm["required"]) <= set(warm["reused"]), "event parser lost deterministic reuse")
    for rule, slot, path, mode, owner in [
        ("no_files", leaf, "os", "production", "verification"),
        ("event_tests", leaf, "os/exec", "test", "verification"),
        ("no_toolchain", leaf, "go/parser", "production", "verification"),
        ("no_driver", leaf, "example.org/bubbleengine/internal/verify", "production", "verification"),
        ("no_worktree", "command/compat", "os", "production", "command"),
        ("choice_tests", "selection/compat", "os", "test", "selection"),
        ("storage_independent", "repository/store", "example.org/bubbleengine/internal/verify", "production", "repository"),
        ("no_driver", "repository/transfer", "example.org/bubbleengine/internal/verify", "production", "repository"),
    ]:
        forbidden_import(tool, project, rule, slot, path, mode, owner)
    # A one-sided implementation edit changes its pin even when the code
    # still compiles. Full-root verification must stop before any Go process.
    choice = project / "cmd/be/internal/compat/choice.go"
    original = choice.read_bytes()
    try:
        draft = original + b"\n// One-sided change.\n"
        choice.write_bytes(draft)
        reply = json.loads(run(project, tool, "test", "--draft", "command/compat", expect=3))
        r = reply["data"]
        require(not reply["ok"] and not r["ran"] and not r["processes"] and choice.read_bytes() == draft
                and any(x["owner"] == "." and x["rule"] == "one_decision" and x["status"] == "reject"
                        and x["at"] == "selection/compat" for x in r["architecture"]), "accepted a split pin")
    finally:
        choice.write_bytes(original)
    require(be(tool, project, "status", "--files") == before, "composition checks changed the selection")
    return dict(scope=sorted(owners), eventTests=len(warm["required"]), paired=True)


def placement_checks(tool, project):
    """Move three engine children in one proposal. Do not adopt the preview."""
    status = be(tool, project, "status", "--files")
    proposal = project.parent / "placement.json"
    be(tool, project, "plan", "--move", "selection=internal/choices",
       "--move", "repository=internal/storage", "--move", "boundary=internal/types", "--out", proposal)
    preview = be(tool, project, "change", proposal, "--preview")
    view = be(tool, project, "view", "--plan", proposal)
    old = view["previous"]
    layout = {p["slot"]: p["dir"] for p in old["positions"]}
    require(all(layout[at] == "internal/" + at for at in (
        "boundary", "selection", "selection/model", "selection/compat", "repository",
        "repository/store", "repository/provenance", "repository/transfer")),
        "unexpected source layout for the engine move")
    require({"internal/selection/zz_bubble.go", "internal/selection/selection_doc.md",
             "internal/repository/repository_doc.md"} <= old["files"].keys()
            and not any(name.startswith("internal/") and name.count("/") == 1 for name in old["files"]),
            "misplaced forwarding package or generated documentation")
    require(status["root"] == old["root"] != view["root"] == preview["candidate"] and
            not preview.get("withdrawals") and not preview.get("blocked") and not preview.get("lost"),
            "unexpected change of consumer requirements")
    before, after = ({p["slot"]: p["ref"] for p in v["positions"]} for v in (old, view))
    require(before.keys() == after.keys() and before["selection/compat"] == after["command/compat"]
            and [at for at in before if before[at] != after[at]] == ["."], "rehashed a child on movement")
    require(all(old["sources"][ref] == view["sources"][ref] for at, ref in before.items() if at != "."),
            "movement modified stored source")
    moved = {x["slot"] for x in preview["changes"] if x["kind"] == "moved"}
    require(preview["changes"] == view["changes"] and
            moved == {at for at in before if at.split("/")[0] in ("selection", "repository", "boundary")},
            "view does not disclose the moved occurrences")
    prefix = view["module"] + "/internal/"
    packages = view["graph"]["packages"]
    for owner, target, previous in [("choices/model", "types", "boundary"),
                                    ("storage/store", "choices", "selection"),
                                    ("choices", "choices/model", "selection/model")]:
        imports = packages[prefix + owner]["imports"]
        require(prefix + target in imports and prefix + previous not in imports,
                f"unprojected import in {owner}")
    require(view["architecture"] and all(a["status"] == "pass" for a in view["architecture"]) and
            len(view["architecture"]) == len(old["architecture"]) and len(view["claims"]) == len(old["claims"]),
            "lost a rule after movement")
    require(be(tool, project, "status", "--files") == status, "placement preview changed checkout or selection")
    return dict(candidate=view["root"], pinned=len(before) - 1, moved=sorted(moved))


def single_version_check(tool, project):
    """Exercise the replaceable verifier from the engine tour on the real snapshot."""
    before = be(tool, project, "status", "--files")
    require(not any(before["files"].values()), "expected a clean disposable engine")
    folder = project / "internal/verify"
    files = {folder / name: (folder / name).read_bytes() for name in ("window.go", "window_test.go")}
    try:
        for path in files:
            path.write_bytes((ROOT / "examples/scripts/single" / path.name).read_bytes())
        checks = be(tool, project, "test", "--draft", "verification/verify",
                    "--at", "verification/verify", "--force")
        expected = {"TestOneSuccessfulVersion", "TestMovingRetiresPreviousPackage"}
        passed = {name.rpartition("::")[2] for name in checks["passed"]}
        require(expected <= passed and not checks["reused"], "single-version policy untested")
    finally:
        for path, data in files.items():
            path.write_bytes(data)
    require(be(tool, project, "status", "--files") == before, "draft changed checkout or selection")
    return sorted(expected)


def module_versions():
    """The CI toolchain comes from engine/go.mod. Keep all shipped modules on it."""
    paths = [ROOT / "engine/go.mod", ROOT / "plugins/atlas/go.mod",
             ROOT / "plugins/clean/go.mod", ROOT / "plugins/guard/go.mod"]
    paths.extend(sorted((ROOT / "examples/projects").rglob("go.mod")))
    versions = {}
    for path in paths:
        name = path.relative_to(ROOT).as_posix()
        info = json.loads(run(ROOT, "go", "mod", "edit", "-json", path))
        require(info.get("Go") and not info.get("Toolchain"), f"{name}: expected one go directive, no toolchain override")
        versions[name] = info["Go"]
        require(info["Go"] == versions["engine/go.mod"],
                f"{name}: go {info['Go']} differs from engine/go.mod ({versions['engine/go.mod']})")
    return versions


def checks(work, result):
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
        ("clean", "plugins/clean", "clean", "."),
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
    result["step"] = "Clean observations, shared version and boundaries"
    result["clean"] = clean_checks(work, tool, programs["clean"], snapshots["clean"][0])
    result["step"] = "first change"
    print(run(ROOT, "go", "test", "-count=1", "-v", "ci/first_test.go"))
    result["step"] = "settlement"
    shop = work / "settlement"
    shop.mkdir()
    be(tool, shop, "init", ROOT / "examples/projects/reports/settle.json")
    native = work / "native"
    be(tool, shop, "export", native)
    output = run(native, "go", "test", "-count=1", "-v", "./...")
    require("--- PASS: TestSettlementCreatesOneNewStatement " in output, output)
    result["step"] = "refunds"
    run(ROOT, sys.executable, "-B", ROOT / "examples/scripts/demo.py", "shop", work / "refund", "--bin", bins)
    require(read(work / "refund/result.json")["pluginsRemoved"], "plugin copies still present")
    result["step"] = "fixed vendor inputs"
    result["vendor"] = fixed_checks(work / "deps", tool)
    result["step"] = "offline exchange"
    run(ROOT, sys.executable, "-B", ROOT / "examples/scripts/exchange.py", work / "exchange", "--be", tool)
    result["exchange"] = read(work / "exchange/result.json")
    require(result["exchange"]["ok"], "incomplete exchange")
    result["step"] = "open engine"
    project = work / "model"
    project.mkdir()
    root = be(tool, project, "open", snapshots["be"][0])["root"]
    require(root == result["snapshots"]["be"]["root"], "opened the wrong engine root")
    result["step"] = "in-memory provenance"
    result["provenance"] = memory_checks(tool, project)
    result["step"] = "engine compositions"
    result["composition"] = composition_checks(tool, project)
    result["step"] = "explain, isolated Go debugging and draft watches"
    result["diagnostics"] = diagnostic_checks(work, tool, project, forbidden_import)
    result["step"] = "position-independent engine"
    result["placement"] = placement_checks(tool, project)
    result["step"] = "single-version verifier draft"
    result["single"] = single_version_check(tool, project)
    result.update(step="done", ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, help="a new directory outside the checkout")
    opts = parser.parse_args()
    work = opts.directory.resolve()
    require(not work.is_relative_to(ROOT), "choose an unused path outside the checkout")
    work.mkdir()
    result = dict(ok=False, platform=platform.platform(), tools={}, snapshots={}, step="environment")
    try:
        checks(work, result)
    except Exception as exc:
        result["failure"] = str(exc)
        raise
    finally:
        print(save(work / "summary.json", result))


if __name__ == "__main__":
    main()
