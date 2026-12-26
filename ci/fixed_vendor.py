"""Build a real offline fixture from the installed, complete Go SDK."""
from pathlib import Path
import json
import shutil

from demo import be, digest, require, run, save


def inputs(out):
    cmd = Path(run(out, "go", "env", "GOROOT")) / "src/cmd"
    index = (cmd / "vendor/modules.txt").read_text("utf8").splitlines()
    modules, lines = [], []
    for module, package in (("golang.org/x/mod", "semver"), ("golang.org/x/sync", "errgroup")):
        start = next(i for i, line in enumerate(index) if line.startswith("# " + module + " v"))
        path = module + "/" + package
        require(path in index, "full project SDK required")
        modules.append(index[start][2:])
        lines.extend([index[start], index[start + 1], path])
        shutil.copytree(cmd / "vendor" / path, out / "vendor" / path)
        for name in ("LICENSE", "PATENTS"):
            shutil.copyfile(cmd / "vendor" / module / name, out / "vendor" / module / name)
    sums = (cmd / "go.sum").read_text("utf8").splitlines()
    (out / "go.sum").write_bytes("".join(s + "\n" for s in sums if any(
        s.startswith(m + " ") or s.startswith(m + "/go.mod ") for m in modules)).encode())
    (out / "go.mod").write_bytes(("module example.org/catalog\n\ngo 1.27.5\n\nrequire (\n" +
                                  "".join("\t" + m + "\n" for m in modules) + ")\n").encode())
    (out / "vendor/modules.txt").write_bytes(("\n".join(lines) + "\n").encode())
    return modules


def code(folder, pkg, source, case):
    dest = folder / pkg
    dest.mkdir()
    (dest / "value.go").write_bytes(f"package {pkg}\n{source}\n".encode())
    (dest / "value_test.go").write_bytes(
        f'package {pkg}\nimport "testing"\nfunc TestValue(t *testing.T){{if {case}{{t.Fatal("value")}}}}\n'.encode())


def check_rule(work, tool, source):
    # Only errgroup imports context. The root must still be able to forbid it.
    module = work / "module"
    module.mkdir()
    for name in ("go.mod", "go.sum"):
        shutil.copyfile(source / name, module / name)
    shutil.copytree(source / "vendor", module / "vendor")
    proposal = dict(root="catalog", assets=[
        dict(id="jobs", source="source/jobs", go="jobs"),
        dict(id="boundary", effect="pure", assertions=[
            {"version": 1, "for": dict(kind="position", at="jobs"),
             "forbid": dict(kind="dependency", at="=at", mode="production", path="context")}]),
        dict(id="catalog", source="module", slots=[dict(id="jobs", ref="jobs")], bindings=[
            dict(id="no_context", target="self", timing="architecture", check="boundary")])])
    project = work / "rejected"
    project.mkdir()
    receipt = json.loads(run(project, tool, "init", save(work / "guard.json", proposal), expect=3))
    require(not receipt["ok"] and "no_context" in receipt["error"] and '"path":"context"' in receipt["error"],
            "transitive architecture rule not applied")
    checks = receipt["data"].get("verification", receipt["data"])
    require(not checks.get("ran") and not checks.get("processes") and any(
        a["owner"] == "." and a["at"] == "jobs" and a["rule"] == "no_context" and a["status"] == "reject"
        for a in checks["architecture"]), "wrong site or late refusal")


def fixed_checks(work, tool):
    work.mkdir()
    src = work / "source"
    src.mkdir()
    modules = inputs(src)
    code(src, "plain", "func ID(n int)int{return n}", "ID(7)!=7")
    code(src, "tags", 'import "golang.org/x/mod/semver"\nfunc Valid(s string)bool{return semver.IsValid(s)}',
         '!Valid("v1.2.0")||Valid("bad")')
    code(src, "jobs", 'import "golang.org/x/sync/errgroup"\nfunc OK()bool{var g errgroup.Group;return g.Wait()==nil}',
         "!OK()")
    app = work / "catalog"
    app.mkdir()
    flags = ("import", src, "--id", "catalog", "--portable")
    ready = be(tool, app, *flags, "--preview")
    require(len(ready["packages"]) == 3 and not any(name.startswith("vendor/") for name in ready["generated"]),
            "vendor sources became user packages")
    be(tool, app, *flags, "--expect", ready["digest"])
    fixed = be(tool, app, "view")
    graph = fixed["graph"]
    require(len(graph["dependencies"]) == 2 and all(f["owner"] == "." and not f["generated"]
            for k, f in fixed["files"].items() if k.startswith("vendor/")), "bad fixed inputs")
    full = be(tool, app, "test", "--force")
    hot = be(tool, app, "test")
    plain = "example.org/catalog/plain::TestValue"
    require(len(full["ran"]) == 3 and not full["reused"] and hot["reused"] == [plain]
            and set(hot["ran"]) | {plain} == set(full["passed"]), "unmodeled code reused")
    review = be(tool, app, "explain", "--at", "jobs", "--limit", "pure")
    require(any(c["need"]["kind"] == "unknown" for c in review["capabilities"]["conflicts"]),
            "approval is not a purity proof")
    part = app / "vendor/golang.org/x/mod/semver/semver.go"
    original = part.read_bytes()
    try:
        part.write_bytes(original + b"\n// one changed fixed input\n")
        reasons = be(tool, app, "explain", "--draft", ".")["reuse"]["packages"]
        via = ["example.org/catalog/tags", "golang.org/x/mod/semver"]
        require(reasons[via[0]]["changes"][0]["via"] == via and
                be(tool, app, "publish", ".", "--preview")["affected"] == via[:1], "unrelated invalidation")
    finally:
        part.write_bytes(original)
    debug = be(tool, app, "debug", "--func", "tags.Valid", "--args", '["v1.2.0"]', "--run")
    require(debug["advisory"] and debug["trace"]["values"] == [True], "lost a fixed debug dependency")
    native = work / "native"
    be(tool, app, "export", native)
    run(native, "go", "test", "-mod=vendor", "-count=1", "./...")
    require(digest(part) == digest(native / part.relative_to(app)), "vendor export drift")
    check_rule(work, tool, src)
    return dict(root=fixed["root"], modules=modules, reused=hot["reused"], affected=via[:1])
