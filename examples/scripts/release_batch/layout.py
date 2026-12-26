"""The Go caller, three phases, coverage and approved source inventories."""
import json
import shutil

from native import HERE, PACKAGES, digest, inventory, require

SIG = "func(int, string) (int, error)"


def save(path, value):
    with path.open("x", encoding="utf8", newline="\n") as stream:
        json.dump(value, stream, indent=2, sort_keys=True)
        stream.write("\n")
    return path


def contract(source):
    return dict(id="gate", source=source, go="gate", effect="unknown",
                doc="Count accepted versions before the first downgrade.",
                ports=[dict(id="Check", dir="give", sig=SIG, impl="check",
                            failures=[dict(id="old", code="be:domain.TooOld")])],
                bindings=[dict(id="positive", target="self.Check", timing="run", phase="before",
                               check="minimum/1", want=1),
                          dict(id="prefix", target="self.Check", timing="run", phase="after",
                               check="minimum/1", want=1),
                          dict(id="report", target="self.Check", timing="run", phase="on_failure",
                               check="observe/1", probe="watch")])


def recipe(no_process=False):
    checks = []
    for phase, name in (("before", "minimum/1"), ("after", "minimum/1"), ("on_failure", "observe/1")):
        condition = dict(kind="binding", at="=at", port="=port", owner="gate",
                         timing="run", phase=phase, check=name)
        if name == "minimum/1":
            condition["want"] = "1"
        else:
            condition["probe"] = "$observer"
        checks.append({"version": 1, "for": dict(kind="port", at="gate", direction="give"),
                       "require": condition})
    if no_process:
        checks.append({"version": 1, "for": dict(kind="position", at="gate"),
                       "forbid": dict(kind="dependency", at="=at", mode="production", path="os/exec")})
    return dict(root="releases", assets=[
        dict(id="domain", source="domain", go="domain"),
        dict(id="watch", source="watch", go="watch"),
        contract("original"),
        dict(id="consumer", go="main", source="consumer", ports=[dict(id="Count", dir="need", sig=SIG)]),
        dict(id="coverage", effect="pure", assertions=checks),
        dict(id="releases", source="module",
             targets=[dict(name=k, slot=k) for k in ("gate", "consumer", "domain")],
             slots=[dict(id="gate", ref="gate"), dict(id="domain", ref="domain"),
                    dict(id="consumer", ref="consumer", dir="cmd/batch")],
             links=[dict(need="consumer.Count", give="gate.Check")],
             bindings=[dict(id="checked_batch", timing="architecture", target="self",
                            check="coverage", **{"with": {"observer": "@watch"}})])])



def replacement():
    return dict(root="gate", assets=[dict(id="watch", source="watch", go="watch"), contract("candidate")])


def inputs(spec, language):
    for name in ("watch", "domain", "consumer"):
        shutil.copytree(HERE / name, spec / name, ignore=shutil.ignore_patterns("reviewed.json"))
    for name, origin in (("original", "go"), ("candidate", "bridge")):
        shutil.copytree(HERE / origin, spec / name)
        shutil.copyfile(HERE / "common/input.go", spec / name / "input.go")
    (spec / "module").mkdir()
    (spec / "module/go.mod").write_bytes(b"module example.org/releases\n\ngo 1.27.5\n")
    assets = spec / "candidate/assets"
    shutil.copytree(HERE / language, assets, ignore=shutil.ignore_patterns("__pycache__"))
    shutil.copyfile(HERE / "minimum.txt", assets / "minimum.txt")
    save(assets / "dependency.json", PACKAGES[language])
    return assets


def reviewed_inputs(spec, language):
    reviewed = json.loads((HERE / "consumer/reviewed.json").read_bytes())
    original = dict(reviewed["go"])
    target = {**reviewed["bridge"], **reviewed[language]}
    require(inventory(spec / "original") == original, "review the native baseline")
    require(inventory(spec / "candidate") == target, "review the gate, logical sources and dependency lock")
    return original, target, reviewed["generated"]


def customer(spec, language, workers):
    original, target, generated = reviewed_inputs(spec, language)
    # Both independent layouts come from the reviewed sources, before the
    # provider can offer a replacement. Never approve observed wrapper bytes.
    stamp = save(spec / "candidate/assets/runtime.json", workers)
    target["assets/runtime.json"] = digest(stamp)
    for files in (original, target):
        files.update(generated)
    save(spec / "consumer/approved.json", dict(go=original, worker=target))
    for name in ("candidate", "original", "consumer"):
        for file in (spec / name).glob("*.go"):
            file.write_bytes(file.read_bytes().replace(b'"example.org/releases/domain"', b'"be:domain"'))
    save(spec / "baseline.json", recipe())
    save(spec / "no-process.json", recipe(True))
    save(spec / "candidate.json", replacement())
