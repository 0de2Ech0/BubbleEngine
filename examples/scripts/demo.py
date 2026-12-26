"""Run a local tour in an unused directory. Python 3.10+, standard library."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import statistics
import subprocess
import sys
import time

ROOT = Path(__file__).resolve().parents[2]
ENV = dict(os.environ, GOENV="off", GOWORK="off", GOPROXY="off", GOSUMDB="off",
           GOTOOLCHAIN="local", CGO_ENABLED="0", GOFLAGS="")
ENV.pop("BE_IDENTITY", None)


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def executable(name):
    return name + (".exe" if os.name == "nt" else "")


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def read(path):
    return json.loads(path.read_bytes())


def save(path, value):
    with path.open("x", encoding="utf8", newline="\n") as stream:
        json.dump(value, stream, ensure_ascii=False, indent=2)
        stream.write("\n")
    return path


def run(cwd, *args, expect=0):
    proc = subprocess.run(args, cwd=cwd, env=ENV, capture_output=True, timeout=900)
    text = proc.stdout.decode("utf8", "replace").strip()
    if proc.returncode != expect:
        raise RuntimeError(f"{list(map(str, args))!r} in {cwd} exited {proc.returncode}\n"
                           + proc.stderr.decode("utf8", "replace")[-1200:] + text[-2200:])
    return text


def build(src, target, package="./cmd/be"):
    run(src, "go", "build", "-trimpath", "-buildvcs=false", "-mod=readonly", "-o", target, package)
    return target


def be(tool, cwd, *args, refusal=None, receipt=None):
    out = json.loads(run(cwd, tool, *args, expect=3 if refusal else 0))
    require(out["schema"] == 1 and out["ok"] == (not refusal), out)
    if receipt:
        save(receipt, out)
    if refusal:
        require(all(term in out["error"] for term in refusal), out["error"])
        return out["error"]
    return out["data"]


def atlas(binary, view, page, receipt=None):
    args = ["--receipt", receipt] if receipt else []
    run(page.parent, binary, view, "--html", page, "--pr", page.with_suffix(".md"),
        "--json", page.with_suffix(".report.json"), *args)
    print("打开", page)
    return read(page.with_suffix(".report.json"))


def show(tool, cwd, *args):
    print(run(cwd, tool, "--human", *args))


def handoff(browser, view, proposal, *options):
    note = view.with_suffix(".guide.md")
    data = json.loads(run(note.parent, browser, view, "--at", "west.Quote", "--proposal", proposal,
                          "--guide", note, *options))["guide"]
    require(not data["ambiguous"] and data["proposalSHA256"] == digest(proposal), "wrong proposal")
    site, = data["sites"]
    rule, = site["architecture"]
    require(site["slot"] == "west" and site["port"] == "Quote" and site["sameVersion"] == ["north", "south"]
            and site["runtimeCalls"] == "unknown" and rule["owner"] == "." and rule["id"] == "refunds",
            "guide lost the site or rule owner")
    print("交接指南", note)
    return data["stage"], site, rule["status"], data["evidence"]


def shop(work, programs):
    """Ask BE to reject the incomplete change, then combine two edits."""
    tool, browser, editor = programs["be"], programs["atlas"], programs["guard"]
    sample = ROOT / "examples/projects/freight"
    project = work / "shop"
    project.mkdir()
    be(tool, project, "init", sample / "shop.json")
    terms = be(tool, project, "inspect", ".")["asset"]["bindings"]
    refund = next(t for t in terms if t["id"] == "north_refund")
    policy = be(tool, project, "publish-check", sample / "coverage.json")["ref"]
    rule = read(ROOT / "examples/scripts/refunds.json")
    require(rule["check"] == policy and all(rule["with"][k] == refund[k] for k in ("check", "probe")),
            "the coverage example targets another version of the store")
    base = be(tool, project, "bind", ".", save(work / "rule.json", rule))["root"]
    channel, gap, joint = (work / name for name in ("channel.json", "gap.json", "joint.json"))
    print("1  复制北区到西区。商店要求每个报价端口验证退款明细。")
    be(tool, project, "plan", "--slot", "west=north", "--out", channel)
    be(tool, project, "view", "--plan", channel, "--out", gap)
    atlas(browser, gap, work / "gap.html")
    stage, site, status, evidence = handoff(browser, gap, channel)
    require(stage == "preview" and status == "reject" and not site["bindings"]
            and evidence["status"] == "unknown" and not evidence["confirmed"], "preview mistaken for evidence")
    show(tool, project, "change", channel)
    trial = be(tool, project, "change", channel)
    require("west" in trial["blocked"], "missing coverage diagnosis")
    before = be(tool, project, "history")
    state = be(tool, project, "status", "--files")
    reason = be(tool, project, "change", channel, "--confirm", trial["digest"],
                refusal=("west", "refunds", "missing"), receipt=work / "denied.json")
    require(be(tool, project, "history") == before and not (project / "west").exists()
            and be(tool, project, "status", "--files") == state, "partial write")
    print("2  确认仍被拒绝。Guard 按已有的退款案例起草补挂。")
    suggested = json.loads(run(work, editor, gap, "--group", "returns", "--template", "north_refund",
                               "--from", channel, "--out", joint))
    require(not suggested["blocked"] and suggested["changes"] == 1, suggested)
    request = read(joint)
    source, addition = request["edits"]
    check = addition["binding"]["after"]
    require(source == read(channel)["edits"][0] and check["target"] == "west.Quote"
            and addition["at"] == "." and check["group"] == "returns"
            and all(check.get(k) == refund.get(k) for k in ("check", "probe", "input", "want", "timing")),
            "unexpected edits")
    ready = be(tool, project, "change", joint)
    require(not ready.get("blocked") and len(ready["architecture"]) == 3, ready)
    receipt = work / "receipt.json"
    done = be(tool, project, "change", joint, "--confirm", ready["digest"], receipt=receipt)
    require(done["root"] == ready["candidate"] and len(be(tool, project, "history")) == len(before)+1,
            "unexpected commit")
    view = work / "after.json"
    be(tool, project, "view", "--from", base, "--out", view)
    atlas(browser, view, work / "after.html", receipt)
    native = work / "native"
    be(tool, project, "export", native)
    stage, site, status, evidence = handoff(browser, view, joint, "--receipt", receipt, "--checkout", native)
    claim, = site["bindings"]
    require(stage == "selected" and status == "pass" and evidence["confirmed"] and evidence["status"] == "passed"
            and claim["owner"] == "." and claim["group"] == "returns" and claim["target"] == "west.Quote"
            and claim["test"] in done["verification"]["ran"] and evidence["checkout"] == "matched"
            and [evidence[key] for key in ("required", "ran", "reused")] == [9, 1, 8],
            "expected an adopted refund test and eight reusable obligations")
    print("3  西区和回归契约已一起生效。移除练习目录中两个插件的副本，强制复验。")
    editor.unlink()
    browser.unlink()
    forced = be(tool, project, "test", "--force", receipt=work / "forced.json")
    require(not forced.get("reused") and set(forced["required"]) == set(done["verification"]["required"])
            and set(forced["required"]) <= set(forced["passed"]), "forced verification differs from adoption")
    print("强制复验通过，实跑", len(forced["ran"]), "复用 0")
    run(native, "go", "test", "-count=1", "./...")
    output = run(native, "go", "run", "./cmd/shop")
    require(output == "350 g / north 535 / south 935", output)
    print("原订单入口保持不变，西区另由商店的测试调用。", output)
    return dict(base=base, root=done["root"], denial=reason, added=check, native=output,
                pluginsRemoved=not browser.exists() and not editor.exists())


def rates(work, programs):
    """One quote, two stores. Add a real consumer minimum to the southern counter."""
    tool = programs["be"]
    sample = ROOT / "examples/projects/rates"
    project = work / "market"
    project.mkdir()

    def call(*args, **kw):
        return be(tool, project, *args, **kw)

    def choice(slot):
        return call("inspect", slot)["ref"]

    def state():
        return call("history"), call("status", "--files"), {
            p.relative_to(project).as_posix(): digest(p) for p in project.rglob("*")
            if p.is_file() and ".bubble" not in p.relative_to(project).parts}

    def reject(plan):
        draft = call("change", plan)
        hint = run(project, tool, "--human", "change", plan)
        print(hint)
        require(all(s in hint for s in ["south.Rate", "./south_floor", "minimum/1", "持有者 .", "阶段 after",
                                         "期望 25", "be plan --from", "be change NEW"]), "incomplete guidance")
        before = state()
        reason = call("change", plan, "--confirm", draft["digest"], refusal=("south_floor", "south", "missing"),
                      receipt=work / "denied.json")
        require(state() == before, "incomplete request changed files or history")
        return reason

    print("1  两个柜台共用报价实现。北区重试并恢复，南区保留原错。")
    base = call("init", sample / "market.json")["root"]
    old = choice("north")
    require(old == choice("south"), "expected shared carrier")
    for slot in ("north", "south"):
        show(tool, project, "inspect", slot)
    policy = call("publish-check", sample / "floor-rule.json")["ref"]
    require(policy == read(sample / "supervise.json")["check"], "different coverage rule")
    print("2  商店要求南区报价至少 25 分。只加入监督要求会漏挂实际检查。")
    gap, fixed = work / "gap.json", work / "joint.json"
    call("plan", "--bind", ".=" + str(sample / "supervise.json"), "--out", gap)
    reason = reject(gap)
    print("3  在同一份提案补上商店持有的南区后置检查，核对摘要后一起采用。")
    call("plan", "--from", gap, "--bind", ".=" + str(sample / "south.json"), "--out", fixed)
    ready = call("change", fixed)
    require(not ready.get("blocked") and len(ready["proposal"]["edits"]) == 2, "unexpected repair")
    done = call("change", fixed, "--confirm", ready["digest"], receipt=work / "receipt.json")
    require(done["root"] == ready["candidate"] and choice("north") == choice("south") == old,
            "repair replaced the implementation")
    require("minimum_fee" in run(project, tool, "--human", "inspect", "south"), "no southern check")
    native_expected = state()[2]
    reader = work / "weight.go"
    shutil.copyfile(sample / "compare.go.txt", reader)

    def compare(cwd, north):
        text = run(cwd, "go", "run", reader)
        require(text == f"{north} <nil> 30 <nil>", text)
        print(f"   1000 克订单    北区 {north} 分    南区 30 分")
        return text

    print("4  北区为整公斤订单优惠 2 分。发布后对照未采用的根，再单侧采用、回退。")
    outputs = [compare(project, 30)]
    path = project / "north/rate.go"
    prior = path.read_bytes()
    old_line = b"return 20 + grams/100, nil"
    require(prior.count(old_line) == 1, "different tariff source")
    path.write_bytes(prior.replace(old_line, b"if grams >= 1000 {\n\t\t\treturn 18 + grams/100, nil\n\t\t}\n\t\t" + old_line))
    call("test", "--draft", "north")
    new = call("publish", "north")["ref"]
    require(new != old and choice(".") == done["root"] and choice("north") == old, "publication moved choice")
    path.write_bytes(prior)
    require(digest(path) == native_expected["north/rate.go"], "not restored")
    for pin, expected in [(new, 28), (old, 30)]:
        preview = call("adopt", "north=" + pin, "--preview")
        chosen = call("adopt", "north=" + pin)
        require(preview["candidate"] == chosen["root"] and choice("south") == old, "southern implementation moved")
        outputs.append(compare(project, expected))
    require(choice(".") == done["root"] and state()[2] == native_expected, "rollback changed inputs")
    print("5  导出后移走练习程序，在没有 BE 工作库和插件的目录中运行。")
    native = work / "delivery"
    call("export", native)
    require(not (native / ".bubble").exists() and list(programs) == ["be"], "non-native output")
    tool.unlink()  # The local copy created in this new exercise directory.
    run(native, "go", "test", "-count=1", "./...")
    result = run(native, "go", "run", "./cmd/shop")
    require(all(s in result for s in ["north 23 (<nil>)  south 23 (south.Rate [./minimum_fee minimum/1] minimum 25, got 23)",
                                      "north 17 (<nil>)  south 7 (busy)", "north -4 (", "no route"]), result)
    print(result)
    return dict(base=base, repaired=done["root"], published=new, shared=old, returned=chosen["root"],
                quotes=outputs, denial=reason, native=result, detached=not tool.exists())


def four(work, variants, rounds):
    """A fixed Go application. Alternate order and compare complete receipts."""
    branches = {}
    pins = []
    for label, tool in variants.items():
        app = work / label
        shutil.copytree(ROOT / "examples/projects/four", app)
        preview = be(tool, app, "import", app, "--id", "four", "--preview")
        start = be(tool, app, "import", app, "--id", "four", "--expect", preview["digest"])["root"]
        slots = be(tool, app, "inspect", ".")["asset"]["slots"]
        old = {s["id"]: s["ref"] for s in slots if s["id"] in ("price", "cart")}
        for path, before, after in (("price/price.go", b"return 6", b"return 7"),
                                    ("cart/cart.go", b"*price.Unit()", b"*price.Unit()-2")):
            file = app / path
            raw = file.read_bytes()
            require(raw.count(before) == 1, path)
            file.write_bytes(raw.replace(before, after))
        batch = be(tool, app, "publish", "price", "cart")
        for path in ("price/price.go", "cart/cart.go"):
            shutil.copyfile(ROOT / "examples/projects/four" / path, app / path)
        branches[label] = (app, tool, start)
        pins.append((batch["selections"], old))
        be(tool, app, "test", "--force")
    require(pins[0] == pins[1], "different package inputs")
    rows = []
    for n in range(rounds+1):
        for action, versions in zip(("forward", "back"), pins[0]):
            matched = []
            for label in list(variants)[::(-1 if n % 2 else 1)]:
                app, tool, first = branches[label]
                start = time.perf_counter()
                chosen = be(tool, app, "adopt", *[f"{at}={versions[at]}" for at in ("price", "cart")])
                ms = round(1000*(time.perf_counter()-start), 2)
                checks = chosen["verification"]
                ok = sorted((checks["passed"] or []) + (checks["reused"] or []))
                require(len(ok) == len(checks["required"]) == 4 and set(checks["required"]) == set(ok), ok)
                require(action != "back" or chosen["root"] == first, "not restored")
                matched.append((chosen["root"], ok))
                rows.append(dict(version=label, action=action, trial=n, totalMS=ms,
                                 root=chosen["root"], cases=ok, ran=len(checks["ran"] or []),
                                 reused=len(checks["reused"] or []), processes=len(checks["processes"] or [])))
            require(matched[0] == matched[1], "different result")
    for label, (app, tool, first) in branches.items():
        be(tool, app, "adopt", "price="+pins[0][0]["price"],
           refusal=("TestTotal", "expected 12, got 14"), receipt=work / f"{label}-rejection.json")
        require(be(tool, app, "status")["root"] == first, "unexpected selection")
        for action in ("forward", "back"):
            samples = [r for r in rows if r["trial"] and r["version"] == label and r["action"] == action]
            print(f"  {label:10} {action:8}  {statistics.median(r['totalMS'] for r in samples):8.1f} ms"
                  f"    实跑 {samples[-1]['ran']}    复用 {samples[-1]['reused']}")
    return rows


def engine(work, programs, rounds):
    tool, browser = programs["be"], programs["atlas"]
    project = work / "engine"
    project.mkdir()
    print("1  从固定根重开 BE。只发布另一版 verify，当前程序和选中根不动。")
    snapshot = ROOT / "roots/engine-0.6.bubble"
    root = be(tool, project, "open", snapshot)["root"]
    original = be(tool, project, "inspect", "verification/verify")["ref"]
    for source in ["window.go", "window_test.go"]:
        shutil.copyfile(ROOT / "examples/scripts/single" / source, project / "internal/verify" / source)
    be(tool, project, "test", "--draft", "verification/verify")
    released = be(tool, project, "publish", "verification/verify")
    require(list(released["selections"]) == ["verification/verify"], "unexpected release scope")
    require(released["root"] == root and released["ref"] != original, "publication moved the selection")
    plan, view = work / "switch.json", work / "impact.json"
    be(tool, project, "plan", "--select", "verification/verify="+released["ref"], "--out", plan)
    be(tool, project, "view", "--plan", plan, "--out", view)
    require(not read(view)["publicChanges"], "the alternative changed public commitments")
    impact = atlas(browser, view, work / "impact.html")
    require(any(p["path"] == ["command/entry", "verification/verify"] for p in impact["impact"]), "missing CLI consumer")
    show(tool, project, "change", plan)
    trial = be(tool, project, "change", plan)
    require(not trial.get("blocked") and
            [(c["slot"], c["kind"]) for c in trial["changes"]] == [(".", "ancestor"), ("verification", "ancestor"), ("verification/verify", "edited")],
            "unexpected edit")
    print("2  采用单版证据实现，导出并重建。第二个页面附实际验证回执。")
    receipt = work / "receipt.json"
    done = be(tool, project, "change", plan, "--confirm", trial["digest"], receipt=receipt)
    require(done["root"] == trial["candidate"], "different candidate")
    observed = atlas(browser, view, work / "verified.html", receipt)["actual"]
    require(any(t.endswith("::TestOneSuccessfulVersion") for t in observed["passed"]), "alternative untested")
    print("   实际验证含子测试    实跑", len(observed["ran"] or []), "   复用", len(observed["reused"] or []))
    be(tool, project, "export", work / "previous-src")
    previous = build(work / "previous-src", work / executable("previous"))
    print("3  用刚编译的程序回退到原版，复核快照、普通源码与构建产物。")
    back = be(previous, project, "adopt", "verification/verify="+original)
    require(back["root"] == root, "rollback changed project")
    be(previous, project, "snapshot", work / "restored.bubble")
    require(digest(snapshot) == digest(work / "restored.bubble"), "snapshot changed")
    src = work / "restored-src"
    be(previous, project, "export", src)
    frozen = read(view)["previous"]["files"]
    require({p.relative_to(src).as_posix(): digest(p) for p in src.rglob("*") if p.is_file()}
            == {k: v["sha256"] for k, v in frozen.items()}, "source changed")
    restored = build(src, work / executable("restored"))
    require(digest(previous) != digest(restored), "same executable")
    require(digest(restored) == digest(tool), "rebuilt with different inputs or toolchain")
    print("4  四包计价往返。两版均须拒绝单换价格导致的 14 分账单，联合改动须保持 12 分。")
    print(f"预热一轮后各 {rounds} 轮，显示命令中位耗时和最后一轮的测试事件。")
    rows = four(work, {"single": previous, "window": restored}, rounds)
    require(all(r["ran"] == (0 if r["version"] == "window" else 3) for r in rows if r["trial"]),
            "unexpected verification paths")
    return dict(base=root, single=done["root"], returned=back["root"], original=digest(tool),
                rebuilt=digest(restored), previous=digest(previous), runs=rows)


def main():
    sys.stdout.reconfigure(encoding="utf8", line_buffering=True)
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("tour", choices=["rates", "engine", "shop"])
    p.add_argument("directory", type=Path)
    p.add_argument("--bin", type=Path, help="use copies of local executables instead of building")
    p.add_argument("--rounds", type=int, default=2, help="measured bidirectional selections per version")
    args = p.parse_args()
    require(args.rounds > 0, "use at least one measured round")
    work = args.directory.resolve()
    require(shutil.which("go"), "未找到 go。请把完整 Go SDK 的 bin 目录加入 PATH，核对 go version 后重试。本样品用 Go 1.27.5 排练。")
    require(not work.exists(), f"练习目录 {work} 已存在，内容保持不变。请换一个新目录。")
    work.mkdir()
    tools = work / "bin"
    tools.mkdir()
    programs = {}
    tools_needed = {"engine": ["be", "atlas"], "shop": ["be", "atlas", "guard"], "rates": ["be"]}
    for name in tools_needed[args.tour]:
        target = tools / executable(name)
        if args.bin:
            shutil.copy2(args.bin / target.name, target)
        else:
            print("构建", name)
            if name == "be":
                build(ROOT / "engine", target)
            else:
                build(ROOT / "plugins" / name, target, ".")
        programs[name] = target
    versions = {name: digest(tool) for name, tool in programs.items()}
    if args.tour == "engine":
        result = engine(work, programs, args.rounds)
    else:
        result = {"shop": shop, "rates": rates}[args.tour](work, programs)
    print("完成", save(work / "result.json", dict(result, schema=1, tour=args.tour, tools=versions)))


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, subprocess.TimeoutExpired) as err:
        print("练习未完成。", err, file=sys.stderr)
        sys.exit(1)
