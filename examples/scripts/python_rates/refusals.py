"""Replay each refusal in a separate repository. Feed only these trusted fixtures to BE."""
import argparse
import json
from pathlib import Path

from boundary import ROOT, digest, inspect_tariff, prepare, require, save
from run import DEADLINE, Trial


def change(spec, scenario):
    source = spec / "candidate"
    recipe = json.loads((spec / "python.json").read_bytes())
    carrier = recipe["assets"][1]
    if scenario == "missing-guard":
        carrier["bindings"] = [x for x in carrier["bindings"] if x["id"] != "e_weight"]
    elif scenario == "shared-implementation":
        carrier["ports"][1]["impl"] = "rate"
    elif scenario == "unexpected-export":
        (source / "extra.go").write_bytes(
            b"package carrier\nfunc Extra(region, grams int) (int, error) { return quote(region, grams) }\n")
    elif scenario in {"alias", "dynamic"}:
        path = source / "tariff.py"
        extra = b"Alias = _charge" if scenario == "alias" else b"def __getattr__(name): return _charge"
        path.write_bytes(path.read_bytes() + b"\n" + extra + b"\n")
    elif scenario == "wrong-interpreter":
        (source / "python.sha256").write_bytes(b"0" * 64 + b"\n")
    elif scenario != "read-only":
        raise ValueError(scenario)
    save(spec / "trial.json", recipe)


def reject(run, scenario):
    spec = run.out / "spec"
    prepare(run, dual=scenario in {"missing-guard", "shared-implementation"},
            read_only=scenario == "read-only")
    run.cli("init", "init", spec / "checked.json")
    original = run.state("initial")
    change(spec, scenario)
    detected = None
    if scenario in {"alias", "dynamic"}:
        try:
            inspect_tariff(spec / "candidate/tariff.py")
        except ValueError as exc:
            detected = str(exc)
        require(detected and "incomplete coverage" in detected, f"{scenario} silently excluded")

    # Deliberately use raw BE commands after altering a *known* input. Even
    # when the adapter is skipped the consumer's own gate must still refuse.
    publish = ["publish", "south", "--from", spec / "trial.json", "--force", *DEADLINE]
    if scenario in {"wrong-interpreter", "shared-implementation"}:
        stage, prior = "publish", original
        failure = run.cli(stage, *publish, refuse=True)
    else:
        published = run.cli("publish", *publish)
        stage, prior = "adopt", run.state("published")
        require(prior["status"]["root"] == original["status"]["root"] and
                prior["files"] == original["files"], "publication applied the candidate")
        failure = run.cli(stage, "adopt", "south=" + published["ref"], *DEADLINE, refuse=True)

    require(run.state("refused") == prior, f"{scenario} changed state during refusal")
    data = failure.get("data", {})
    failed = data.get("verification", {}).get("failed") or []
    rejected = [v for v in data.get("architecture") or [] if v["status"] == "reject"]
    if scenario == "shared-implementation":
        require("bypass the checked port" in failure["error"], failure)
    elif scenario == "wrong-interpreter":
        require("example.org/rates/south::TestInterpreter" in failed, failure)
    elif scenario in {"read-only", "missing-guard"}:
        finding, = rejected
        part, port = (".#2", None) if scenario == "read-only" else (".#1", "Express")
        require((finding["owner"], finding["rule"], finding["part"], finding.get("port")) ==
                (".", "checked_rates", part, port), finding)
    else:
        require(failed == ["example.org/rates/acceptance::TestEntryInventory"], failure)
        name = "extra.go" if scenario == "unexpected-export" else "tariff.py"
        require("unreviewed " + name in failure["error"], "wrong inventory failure")
    require(digest(run.be) == run.version["sha256"], f"{scenario}: BE executable changed")
    return dict(stage=stage, unchanged=True, root=prior["status"]["root"], beSHA256=run.version["sha256"],
                failed=failed, rejected=rejected, extraction=detected)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--be", type=Path)
    args = parser.parse_args()
    out = args.out.resolve()
    require(ROOT not in out.parents, "choose an unused directory outside the checkout")
    out.mkdir(parents=True, exist_ok=False)
    tool = args.be.resolve() if args.be else None
    report = {}
    for case in ("missing-guard", "read-only", "unexpected-export", "alias", "dynamic",
                 "wrong-interpreter", "shared-implementation"):
        folder = out / case
        folder.mkdir()
        run = Trial(folder, tool)
        tool = run.be
        report[case] = reject(run, case)
        print(case, report[case]["stage"], "refused, prior state retained", flush=True)
    save(out / "refusals.json", report)


if __name__ == "__main__":
    main()
