"""Prepare an isolated consumer and a south-only candidate from reviewed inputs."""
import ast
import hashlib
import json
import os
from pathlib import Path
import shutil
import sys
import sysconfig

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
RATES = ROOT / "examples/projects/rates"


def require(ok, why):
    if not ok:
        raise ValueError(why)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def save(path, obj):
    with path.open("x", encoding="utf-8", newline="\n") as file:
        json.dump(obj, file, indent=2, ensure_ascii=False, sort_keys=True)
        file.write("\n")


def inspect_tariff(path):
    """Recognize one private function, no initializers, calls, mutation or imports."""
    tree = ast.parse(path.read_bytes(), filename=str(path))
    body = tree.body[1:] if ast.get_docstring(tree) is not None else tree.body
    require(len(body) == 1 and isinstance(body[0], ast.FunctionDef),
            f"{path}: incomplete coverage, expected exactly one function and no module code")
    fn = body[0]
    # Comparing the complete declaration also excludes defaults and decorators.
    pattern = ast.parse("def _charge(region, grams, ready): pass").body[0]
    pattern.body = fn.body
    require(ast.dump(pattern) == ast.dump(fn), f"{path}:{fn.lineno}: unsupported tariff signature")
    allowed = (ast.If, ast.Return, ast.Name, ast.Load, ast.Constant, ast.Compare, ast.Eq,
               ast.BoolOp, ast.And, ast.Tuple, ast.UnaryOp, ast.USub, ast.BinOp, ast.Add, ast.FloorDiv)
    for statement in fn.body:
        for node in ast.walk(statement):
            require(isinstance(node, allowed) and
                    (not isinstance(node, ast.Name) or node.id in {"region", "grams", "ready"}),
                    f"{path}:{getattr(node, 'lineno', fn.lineno)}: incomplete coverage at {type(node).__name__}")
    return {"function": fn.name, "line": fn.lineno, "end": fn.end_lineno, "sha256": digest(path)}


def runtime():
    name = "python.exe" if os.name == "nt" else "python3"
    location = shutil.which(name)
    require(sys.implementation.name == "cpython" and sys.version_info >= (3, 10), "requires CPython 3.10+")
    require(location and Path(location).is_absolute() and Path(location).samefile(sys.executable),
            f"run this example with the {name} on PATH")
    return {"name": name, "version": sys.version.split()[0], "sha256": digest(Path(location)),
            "implementation": sys.implementation.name, "platform": sysconfig.get_platform(),
            "soabi": sysconfig.get_config_var("SOABI"), "extension": sysconfig.get_config_var("EXT_SUFFIX"),
            "flags": ["-I", "-S", "-B", "-c"],
            "deadlineMs": 5000, "attempts": 1}


def inventory(folder):
    actual = {}
    for p in sorted(folder.iterdir()):
        require(p.is_file() and not p.is_symlink(), f"unexpected path {p}")
        actual[p.name] = digest(p)
    return actual


def guard(read_only):
    # @watch is resolved by BE when the consumer is initialized. The old
    # owner therefore pins its observer before publication of any replacement.
    all_ports = {"version": 1, "for": dict(kind="port", at="south", direction="give"),
                 "require": dict(kind="binding", at="=at", port="=port", owner="south",
                                 timing="run", phase="before", check="minimum/1", want="1", probe="$watch")}
    assertions = [all_ports]
    if read_only:
        assertions.append({"version": 1, "for": dict(kind="position", at="south"),
                           "require": dict(kind="effect", at="=at", source="=at",
                                           need="read", read="ready.txt", static="literal read")})
    return dict(id="entrycheck", effect="pure", assertions=assertions)


def reviewed_document(run, carrier, expected):
    # Only the interpreter stamp varies by host. Resolve the full carrier
    # reference in a separate shop before freezing the consumer inventory.
    project = run.out / "review"
    project.mkdir()
    recipe = json.loads((RATES / "market.json").read_bytes())
    assets = {a["id"]: a for a in recipe["assets"]}
    assets["carrier"]["id"] = "native"
    north, = (s for s in assets["market"]["slots"] if s["id"] == "north")
    north["ref"] = "native"
    recipe["assets"].append(carrier)
    path = run.out / "spec/review.json"
    save(path, recipe)
    run.cli("review-init", "init", path, project=project)
    doc = "south/south_doc.md"
    owner = run.cli("review-owner", "where", doc, project=project)
    ref = owner["ref"].encode()
    data = (project / doc).read_bytes()
    require(owner["generated"] and owner["slot"] == "south" and ref.startswith(b"carrier@")
            and data.count(ref) == 1 and hashlib.sha256(data.replace(ref, b"carrier@REF")).hexdigest() == expected,
            "unreviewed south documentation or incorrect carrier reference")
    return hashlib.sha256(data).hexdigest()


def prepare(run, dual=False, read_only=False):
    """Freeze the customer's permitted file sets before accepting a candidate."""
    out = run.out
    interpreter = runtime()
    spec = out / "spec"
    shutil.copytree(RATES, spec)
    recipe = json.loads((spec / "market.json").read_bytes())
    assets = {a["id"]: a for a in recipe["assets"]}
    market = assets["market"]
    market["slots"].append(dict(id="acceptance", ref="acceptance"))
    market["bindings"].append({"id": "checked_rates", "target": "self", "timing": "architecture",
                               "check": "entrycheck", "with": {"watch": "@watch"}})
    recipe["assets"].extend([guard(read_only), dict(id="acceptance", source="acceptance", go="acceptance")])
    review = json.loads((HERE / "consumer/reviewed.json").read_bytes())
    approved = {"go": dict(review["go"]), "python": dict(review["python"])}
    approved["go"]["zz_bubble.go"] = review["wrapper"]["single"]
    approved["python"]["zz_bubble.go"] = review["wrapper"]["dual" if dual else "single"]
    stamp = (interpreter["sha256"] + "\n").encode()
    approved["python"]["python.sha256"] = hashlib.sha256(stamp).hexdigest()
    if dual:
        approved["python"].update(review["dual"])
    consumer = spec / "acceptance"
    consumer.mkdir()
    shutil.copyfile(HERE / "consumer/boundary_test.go", consumer / "boundary_test.go")
    save(spec / "checked.json", recipe)

    # The native carrier and the Python version share identity and failure
    # permissions. Launching a child is outside BE's literal-read analysis.
    carrier = dict(assets["carrier"], source="candidate", effect="unknown",
                   doc="Python tariff, one local child per checked call. Requires the approved interpreter.")
    candidate = spec / "candidate"
    candidate.mkdir()
    for name in review["python"]:
        shutil.copyfile(HERE / "provider" / name, candidate / name)
    if dual:
        shutil.copyfile(HERE / "dual/express.go", candidate / "express.go")
        carrier["ports"] = carrier["ports"] + [dict(carrier["ports"][0], id="Express", impl="express")]
        extra = [dict(b, id="e_" + b["id"], target="self.Express") for b in carrier["bindings"]]
        carrier["bindings"] = carrier["bindings"] + extra
    (candidate / "python.sha256").write_bytes(stamp)
    implementation = inspect_tariff(candidate / "tariff.py")
    require(inventory(candidate) == {n: h for n, h in approved["python"].items() if n != "zz_bubble.go"},
            "provider changed, review the code and coverage before issuing new approval")
    approved["go"]["south_doc.md"] = review["document"]["go"]
    approved["python"]["south_doc.md"] = reviewed_document(
        run, carrier, review["document"]["dual" if dual else "single"])
    save(consumer / "approved.json", approved)
    save(spec / "python.json", {"root": "carrier", "assets": [assets["watch"], carrier]})
    return {"runtime": interpreter, "tariff": implementation, "approved": approved,
            "policy": "literal-read-only" if read_only else "trusted-local-process"}
