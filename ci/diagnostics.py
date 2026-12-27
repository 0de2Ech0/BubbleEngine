"""Independent checks for advisory commands on trusted, disposable projects."""
import json

from demo import ROOT, be, digest, require, run


def contents(root):
    return {p.relative_to(root).as_posix(): digest(p) for p in root.rglob("*") if p.is_file()}


def debug_boundaries(tool, project, forbidden_import):
    module = "example.org/bubbleengine/"
    bed = module + "cmd/be/internal/bed"
    dependencies = {
        "os": "os", "process": "os/exec", "entry": module + "cmd/be",
        "store": module + "internal/repository/store", "transfer": module + "internal/repository/transfer",
        "checkout": module + "internal/tree", "verify": module + "internal/verify",
    }
    rules = [("bed_no_" + key, "command/bed", value) for key, value in dependencies.items()]
    rules += [("emit_no_bed", "emit", bed), ("verify_no_bed", "verification/verify", bed),
              ("store_no_bed", "repository/store", bed)]
    before = contents(project)
    for rule, slot, target in rules:
        for mode in ("production", "test"):
            forbidden_import(tool, project, rule, slot, target, mode)
    require(contents(project) == before, "debug boundary refusals changed the engine or its evidence")
    return 2 * len(rules)


def engine_inputs(tool, project):
    """One changed provider, one affected consumer and an untouched sibling."""
    before = contents(project)
    choice = project / "internal/selection/compat/choice.go"
    original = choice.read_bytes()
    try:
        choice.write_bytes(original + b"\n// independent input change\n")
        report = be(tool, project, "explain", "--draft", "selection/compat")
        packages = report["reuse"]["packages"]
        internal = "example.org/bubbleengine/internal/selection/"
        consumer, provider = internal + "model", internal + "compat"
        require(any(delta["via"] == [consumer, provider] and any(
            f["name"] == "internal/selection/compat/choice.go" and f["after"] == digest(choice)
            for f in delta.get("files", [])) for delta in packages[consumer]["changes"]),
            "missing consumer input explanation")
        require(not packages["example.org/bubbleengine/cmd/be/internal/compat"].get("changes"),
                "an edit to one placement was attributed to both")
        require(any(x["rule"] == "one_decision" and x["owner"] == "." and x["status"] == "reject"
                    for x in report["architecture"]), "missing requirement owner")
    finally:
        choice.write_bytes(original)
    data = be(tool, project, "debug", "--func", "selection/model.readable", "--args", "[3]", "--run")
    require(data["advisory"] and not data["stubs"] and data["trace"]["values"] == [False]
            and data["trace"]["calls"] == 1, "wrong function or leaked unrelated dependencies")
    require(contents(project) == before, "diagnostics altered the engine or its evidence")


def rate_calls(work, tool):
    project = work / "diagnostic-rates"
    project.mkdir()
    be(tool, project, "init", ROOT / "examples/projects/rates/market.json")
    before = contents(project)
    review = be(tool, project, "explain", "--at", "north", "--quick", "--limit", "pure")
    reasons = review["reuse"]["packages"]["example.org/rates/north"]
    require(reasons["untracked"][-1] == "log" and any(
        x["need"]["kind"] == "read" for x in review["capabilities"]["conflicts"]), "missing effect path")
    out = work / "diagnostic-go"
    cold = '{"values":[0],"failure":"expired"}'
    cases = [
        ([1, 50001], [], "before", 0, 0, "weight"),
        ([1, 300], ["--raw"], "implementation", 1, 7, None),
        ([1, 300], ["--stub", "cache.Last=" + cold, "--out", out], "returned", 2, 17, "flat"),
        ([1, 300], ["--stub", 'cache.Last={"values":[9],"failure":"no_route"}'], "on_failure", 2, 7, "cached"),
        ([1, 300], ["--stub", "cache.Last=[-4]"], "after", 2, -4, "nonnegative"),
        ([11, 300], [], "implementation", 1, 7, None),
    ]
    for args, opts, outcome, calls, value, rule in cases:
        reply = be(tool, project, "debug", "--at", "north.Rate", "--args", json.dumps(args), "--run", *opts)
        trace = reply["trace"]
        require(reply["advisory"] and "verification" not in reply and trace["args"] == args
                and (trace["outcome"], trace["calls"], trace["values"]) == (outcome, calls, [value]), trace)
        if rule:
            owner = "." if rule in ("flat", "cached") else "north"
            require(any(e.get("rule") == rule and e["owner"] == owner for e in trace["events"]), trace)
        if "--raw" in opts:
            require(trace["failure"] == "busy" and not any("rule" in e for e in trace["events"]), trace)
        if "--out" in opts:
            require(not any((out / sub).exists() for sub in (".bubble", "cache", "south", "counter")),
                    "isolated project included live providers")
            native, = [json.loads(s.removeprefix("BE-Debug/1 ")) for s in run(
                out, "go", "test", "-count=1", "-v", "-run", "^TestBubbleDebug$", "./north").splitlines()
                       if s.startswith("BE-Debug/1 ")]
            require(native["events"] == trace["events"] and native["values"] == [17], "native handoff drift")
    require(contents(project) == before, "rate project changed during debugging")
    return len(cases)


def measurements(work, tool, shop):
    before = contents(shop)
    args = ["debug", "--bench", "--at", "north.Quote", "--args", "[100]", "--stub", "Rate=[8]"]
    for mode, expected in [("full", 8), ("raw", 8), ("wrong", 7)]:
        folder = work / ("bench-" + mode)
        opts = ["--raw"] if mode == "raw" else []
        data = be(tool, shop, *args, "--out", folder, "--expect", json.dumps([expected]), *opts)
        require(data["benchmark"] and data["advisory"] and "verification" not in data, "invalid benchmark")
        code = (folder / "north/zz_bed.go").read_text("utf8")
        require(("minimum" in code) == (mode != "raw") and "beDebugStart(" not in code,
                "relay or trace mismatch")
        command = data["command"]
        log = run(folder, *command[:-1], "-benchtime=10x", command[-1], expect=int(mode == "wrong"))
        require(("unexpected benchmark result" if mode == "wrong" else "allocs/op") in log, log)
    require(contents(shop) == before, "measurement modified a repository")


def draft_watches(work, tool):
    project = work / "diagnostic-shop"
    project.mkdir()
    be(tool, project, "init", ROOT / "examples/projects/shipping/bubble.json")
    measurements(work, tool, project)
    source = project / "north/shipping.go"
    original = source.read_bytes()
    line = b"\treturn Rate(amount)"
    require(original.count(line) == 1, "missing shipping watch site")
    marker = b"\t//bed:watch amount"
    try:
        draft = original.replace(line, marker + b"\n" + line)
        source.write_bytes(draft)
        forced = be(tool, project, "test", "--draft", "north", "--force")
        before = contents(project)
        args = ["debug", "--at", "north.Quote", "--draft", "north", "--args", "[100]", "--stub", "Rate=[8]", "--run"]
        data = be(tool, project, *args)
        watch, = [e for e in data["trace"]["events"] if e["phase"] == "watch"]
        require(watch["variable"] == "amount" and watch["value"] == 100 and data["trace"]["values"] == [8]
                and draft.splitlines()[watch["line"] - 1] == marker, "wrong watch location")
        be(tool, project, "publish", "north", "--preview", refusal=["remove the draft BED"])
        require(contents(project) == before, "debug or refusal wrote evidence")
        source.write_bytes(draft.replace(marker, b"\t//bed:watch amount++"))
        be(tool, project, *args, refusal=["variable"])
        source.write_bytes(draft.replace(marker, b""))
        warm = be(tool, project, "test", "--draft", "north")
        require(data["root"] == forced["root"] == warm["root"] and forced["ran"] and not warm["ran"]
                and set(forced["ran"]) == set(warm["reused"]), "BED changed the stripped input or its proof")
    finally:
        source.write_bytes(original)
    return len(warm["reused"])


def diagnostic_checks(work, tool, project, forbidden_import):
    count = debug_boundaries(tool, project, forbidden_import)
    engine_inputs(tool, project)
    return dict(boundaryRefusals=count, rates=rate_calls(work, tool), strippedReused=draft_watches(work, tool))
