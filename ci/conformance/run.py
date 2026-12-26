"""Offline protocol checks for a trusted checkout, Python 3.10+ and the project Go SDK."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

import delegation
import portable

ROOT = Path(__file__).resolve().parents[2]
PROJECTS = ROOT / "examples/projects"
RATES = ROOT / "examples/scripts/python_rates"


def require(condition, detail):
    if not condition:
        raise ValueError(detail)


def read(path):
    return json.loads(path.read_bytes())


def run(cwd, *args, reject=False):
    p = subprocess.run(args, cwd=cwd, capture_output=True, text=True, encoding="utf8")
    if (p.returncode != 0) != reject:
        raise RuntimeError(f"{args} exit {p.returncode}: {(p.stdout + p.stderr)[-2000:]}")
    return p.stdout


def cli(tool, cwd, label, *args, reject=False):
    raw = run(cwd, tool, *args, reject=reject)
    (cwd.parent / (label + ".json")).write_text(raw, encoding="utf8")
    r = json.loads(raw)
    require(r["schema"] == 1 and r["ok"] is not reject, label)
    data = r.get("data", {})
    require("observations" not in data and "observations" not in data.get("verification", {}), label)
    return r


def tests(cwd, package, *names):
    output = run(cwd, "go", "test", "-count=1", "-v", "-run", "^(" + "|".join(names) + ")$", package)
    for name in names:
        require("--- PASS: " + name + " " in output, f"{package}: missing pass for {name}")


def receipt(out, tool):
    shop = out / "shop"
    shop.mkdir()
    init = cli(tool, shop, "init", "init", PROJECTS / "shipping/bubble.json")
    require(init["observations"] and init["data"]["verification"], "missing init verification")
    full = cli(tool, shop, "force", "test", "--force")
    required = set(full["data"]["required"])
    require(required and required == set(full["data"]["ran"]) and
            full["observations"]["testsMs"] and full["observations"]["packagesMs"], "forced run")
    for mode in ([], ["--quick"]):
        bad = cli(tool, shop, "duplicate" + "".join(mode), "test", "--at", "north",
                  "--at", "south", *mode, reject=True)
        require("duplicate --at" in bad["error"], bad)
    args = ("test", "--at", "north", "--quick")
    quick = cli(tool, shop, "quick", *args, "--force")["data"]
    omitted = {t for t in required if t.startswith("example.org/shop/south::")}
    selected = required - omitted
    require(quick["quick"] and quick["build"] == "built" and any(
        p["arguments"][0] == "build" and "./..." in p["arguments"] and p["exit"] == 0
        for p in quick["processes"]), "quick lost whole-project build")
    require(omitted and selected and set(quick["notRun"]) == omitted and
            set(quick["required"]) == set(quick["ran"]) == selected, "quick scope")
    warm = cli(tool, shop, "warm", *args)
    data = warm["data"]
    require(data["build"] == "reused" and not data["processes"] and not data["ran"] and
            set(data["reused"]) == set(data["required"]) == selected, "expected full reuse")
    require(warm["observations"] and not {"testsMs", "packagesMs", "processCpu"}.intersection(
        warm["observations"]), "stale measurements")
    tests(ROOT / "engine", "./cmd/be", "TestObservationsStayOutsideVerification", "TestVersionedView")
    tests(ROOT / "engine", "./internal/verify", "TestElapsedIsOptionalAndIndependentOfProof",
          "TestAssemblyTargetsDoNotIncludePhysicalNeighbors")
    tests(ROOT / "engine", "./internal/verify/events", "TestElapsedKeepsFractionalMilliseconds",
          "TestOmittedFieldsNeverInheritThePreviousEvent")
    return dict(required=len(required), reused=len(selected), notRun=sorted(omitted),
                lateCommit="afterCommit and response unit tests", elapsed="zero vs absent")


def contracts(out, tool):
    market = out / "market"
    market.mkdir()
    cli(tool, market, "init", "init", PROJECTS / "rates/market.json")
    native = out / "native"
    cli(tool, market, "export", "export", native)
    tests(native, "./counter", "TestRates", "TestIndependentOrders")
    # Count real target entries independently of the wrapper's event stream.
    source = native / "north/rate.go"
    start = "func rate(region, grams int) (int, error) {"
    code = source.read_text("utf8")
    require(code.count(start) == 1, "cannot locate north target")
    source.write_text(code.replace(start, "var calls int\n" + start + "\ncalls++"), encoding="utf8")
    shutil.copyfile(Path(__file__).with_name("calls.go.txt"), native / "north/calls_test.go")
    tests(native, "./north", "TestTargetCalls")
    tests(ROOT / "engine", "./internal/policy", "TestCheckerReadsOnlyOneGrantedInput", "TestMetaBoundary")
    shipping = out / "shipping"
    shipping.mkdir()
    cli(tool, shipping, "shipping-init", "init", PROJECTS / "shipping/bubble.json")
    cli(tool, shipping, "shipping-export", "export", out / "checkers")
    tests(out / "checkers", "./internal/checks/...", "TestVerifierExamples")
    return dict(phases=["before", "after", "on_failure"], verifier=["pass", "reject", "error", "re-entry"])


def check_embed(out, tool):
    """Both the composite and its entry use 'root'. Neither may enter the program's resources."""
    app = out / "embedded"
    (app / "inner").mkdir(parents=True)
    (app / "go.mod").write_bytes(b"module example.org/catalog\n")
    shutil.copyfile(Path(__file__).with_name("embed.go.txt"), app / "main.go")
    (app / "README.md").write_bytes(b"catalog")
    (app / "inner/data.go").write_bytes(b"package inner\n")
    before = run(app, "go", "run", ".")
    require(before.splitlines() == ["catalog", ".", "README.md", "inner", "inner/data.go"], before)
    args = ("import", ".", "--id", "root")
    plan = cli(tool, app, "import-preview", *args, "--preview")["data"]
    docs = plan["generated"]
    require({k: v["slot"] for k, v in docs.items()} == {
        "be_docs/root.root_doc.md": ".", "be_docs/slot.root_doc.md": "root",
        "be_docs/slot.inner_doc.md": "inner"}, docs)
    # Recreate the old preview over these ASCII inputs, before generated
    # artifacts were part of the confirmation.
    old = {k: v for k, v in plan.items() if k not in {"digest", "generated"}}
    pin = hashlib.sha256(json.dumps(old, separators=(",", ":")).encode()).hexdigest()
    bad = cli(tool, app, "import-stale", *args, "--expect", pin, reject=True)
    require("import plan changed" in bad["error"] and not (app / ".bubble").exists(), bad)
    result = cli(tool, app, "import-confirm", *args, "--expect", plan["digest"])
    require(result["data"]["root"] == plan["root"] and run(app, "go", "run", ".") == before,
            "import changed the root or embedded files")
    for name, row in docs.items():
        where = cli(tool, app, "where-" + row["slot"].replace(".", "composite"), "where", name)["data"]
        require(where["generated"] and where["slot"] == row["slot"] and
                where["selectedSHA256"] == row["sha256"] == hashlib.sha256((app / name).read_bytes()).hexdigest(),
                where)
    return dict(root=plan["root"], paths=sorted(docs), resources=before.splitlines()[1:])


def refusal_stages(cases, tool_sha):
    publish = {"wrong-interpreter", "shared-implementation"}
    adopt = {"missing-guard", "read-only", "unexpected-export", "alias", "dynamic"}
    require(isinstance(cases, dict) and set(cases) == publish | adopt, "expected exactly seven refusal cases")
    stages = {}
    for name, row in cases.items():
        require(isinstance(row, dict) and row.get("beSHA256") == tool_sha,
                f"{name}: missing or different BE digest, rerun refusals.py with this executable")
        require(row.get("unchanged") is True and row.get("stage") == ("publish" if name in publish else "adopt"),
                f"{name}: incorrect refusal stage or changed state")
        stages[name] = row["stage"]
    return stages


def language(out, tool, opts, tool_sha):
    shop = out / "shop"
    shop.mkdir()
    cli(tool, shop, "init", "init", PROJECTS / "shipping/bubble.json")
    doc = "south/south_doc.md"
    where = cli(tool, shop, "where", "where", doc)["data"]
    require(where["generated"] is True and where["path"] == doc and where["slot"] == "south", where)
    native = out / "native"
    cli(tool, shop, "export", "export", native)
    require((native / doc).read_bytes().startswith(b"<!-- Generated by BubbleEngine. DO NOT EDIT. -->"), doc)
    tests(ROOT / "engine", "./internal/emit", "TestPositionDocs", "TestRenderRejectsSharedGoOwnerBeforeExport",
          "TestActiveSourceKeepsConditionalNamesAndHeaders",
          "TestPackageBindingsAreLocalToEachMount", "TestPackagedImportsAndAssetsFailClosed",
          "TestPackProjectsSelectorsAndFailureConstants", "TestLogicalTargetsAreIndependentOfThePackingHost",
          "TestNestedObserversFollowTheirOwnPackage", "TestPackingRejectsMixedRuleParameters")
    tests(ROOT / "engine", "./internal/verify", "TestMovingRetainsOneExactReturnPath",
          "TestParentRebindingCannotBypassCollaboratorLimits", "TestWiringRechecksRealizedPackageUnderGrant")
    tests(ROOT / "engine", "./cmd/be", "TestNativeProposalUsesTheProposedPlacement",
          "TestPortableProposalPreservesTypedOwnerAndObserver", "TestMoveTracksWiresAndKeepsConsumerDecisionsExplicit",
          "TestRewireAndAmbiguousMoveRetainDistinctUses")
    run(native, "go", "build", "-o", os.devnull, "./...")
    run(native, "go", "test", "-count=1", "./...")
    report = dict(generated=doc, readme="TestPositionDocs", native=["build", "test"], embed=check_embed(out, tool),
                  portable=portable.check(out / "portable", tool, cli, run, require),
                  pythonRates="not run", refusals="not run")
    run(ROOT, sys.executable, "-B", "-X", "utf8", Path(__file__).with_name("test_evidence.py"))
    rates, refusals = opts.rates, opts.refusals
    if opts.with_python_rates:
        rates, refusals = out / "rates", out / "refusals"
        for script, folder in [("run.py", rates), ("refusals.py", refusals)]:
            run(ROOT, sys.executable, "-B", "-X", "utf8", RATES / script, folder, "--be", tool)
    source = "executed" if opts.with_python_rates else "recorded"
    report["evidence"] = dict(pythonRates=source if rates else "not run",
                              refusals=source if refusals else "not run")
    if rates:
        result = read(rates / "result.json")
        rows = read(rates / "observed.json")
        require(result["ok"] is True and result["be"]["sha256"] == tool_sha
                and "example.org/rates/acceptance::TestEntryInventory" in result["tests"]
                and set(rows) in ({"Rate"}, {"Rate", "Express"}), "wrong adapter evidence")
        for entry, cases in rows.items():
            over = [c for c in cases if c["grams"] == 50001]
            require(len(cases) == 8 and len(over) == 2 and all(
                c["code"] == "weight" and c["calls"] and not any(c["calls"].values()) for c in over), entry)
        copy = out / "inventory"
        shutil.copytree(rates / "python-export", copy)
        tests(copy, "./acceptance", "TestEntryInventory")
        for name in ("zz_bubble.go", "south_doc.md"):
            path = copy / "south" / name
            original = path.read_bytes()
            path.write_bytes(original + b"\n")
            log = run(copy, "go", "test", "-count=1", "-run", "^TestEntryInventory$", "./acceptance", reject=True)
            require("south: unreviewed " + name in log, log)
            path.write_bytes(original)
        report["pythonRates"] = {entry: len(cases) for entry, cases in rows.items()}
    if refusals:
        report["refusals"] = refusal_stages(read(refusals / "refusals.json"), tool_sha)
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--be", type=Path)
    parser.add_argument("--with-python-rates", action="store_true", help="also run the adapter and seven refusals")
    parser.add_argument("--rates", type=Path, help="check existing python_rates/run.py output")
    parser.add_argument("--refusals", type=Path, help="check existing refusals.py output")
    opts = parser.parse_args()
    out = opts.out.resolve()
    if out.is_relative_to(ROOT) or out.exists() or (opts.with_python_rates and (opts.rates or opts.refusals)):
        parser.error("use a new directory outside the checkout and only one adapter evidence source")
    out.mkdir(parents=True)
    os.environ.update(GOWORK="off", GOENV="off", GOFLAGS="", GOPROXY="off", GOSUMDB="off",
                      GOTOOLCHAIN="local", CGO_ENABLED="0", GOTELEMETRY="off")
    os.environ.pop("BE_IDENTITY", None)
    tool = opts.be.resolve() if opts.be else out / ("be.exe" if os.name == "nt" else "be")
    summary = dict(ok=False, protocols={}, be=str(tool))
    try:
        if not opts.be:
            run(ROOT / "engine", "go", "build", "-trimpath", "-buildvcs=false", "-o", tool, "./cmd/be")
        summary["beSHA256"] = hashlib.sha256(tool.read_bytes()).hexdigest()
        for name, check in [("p1_receipt", receipt), ("p2_contracts", contracts),
                            ("p3_language", lambda d, b: language(d, b, opts, summary["beSHA256"])),
                            ("p4_isolation", lambda d, b: delegation.check())]:
            folder = out / name
            folder.mkdir()
            start = time.monotonic()
            try:
                result = dict(ok=True, **check(folder, tool))
                require(hashlib.sha256(tool.read_bytes()).hexdigest() == summary["beSHA256"],
                        "BE executable changed during conformance run")
            except Exception as exc:
                result = dict(ok=False, error=str(exc))
            result["seconds"] = round(time.monotonic() - start, 3)
            summary["protocols"][name] = result
            print(name, "PASS" if result["ok"] else "FAIL", result.get("error", result.get("scope", "")), flush=True)
        summary["ok"] = all(r["ok"] for r in summary["protocols"].values())
    finally:
        (out / "summary.json").write_text(json.dumps(summary, indent=2) + "\n", encoding="utf8")
    return int(not summary["ok"])


if __name__ == "__main__":
    sys.exit(main())
