"""Independent negative candidates. Never let their code prepare the worker."""
import copy
import json

from layout import replacement, save
from native import ENTRY, LOCK, digest, require


EXTRA = {
    "python": ("\nshortcut = check\n", '\nimport importlib\nimportlib.import_module("math")\n'),
    "typescript": ("\nexport { check as shortcut }\n", '\nawait import("node:fs")\n'),
    "rust": ("\nfn shortcut() { let alias = run; let _ = alias(1, \"\"); }\n",
             '\nfn other(path: &str) { let _ = std::process::Command::new(path).status(); }\n'),
}


def refusals(t):
    results = {}
    extra, dynamic = EXTRA[t.language]
    entry = "assets/" + ENTRY[t.language]
    for tag, name, tail in [
        ("bypass", "check.go", "\nfunc SideDoor() int { return 0 }\n"),
        ("alias", entry, extra), ("dynamic", entry, dynamic),
        ("lock", "assets/" + LOCK[t.language], "\n"),
        ("unapproved", "assets/dependency.json", '\n{"name":"extra"}\n'),
        ("asset", "assets/minimum.txt", "0.0.0\n"),
    ]:
        file = t.spec / "candidate" / name
        old = file.read_bytes()
        try:
            file.write_bytes(old + tail.encode())
            msg = reject(t, tag, t.spec / "candidate.json", results)
            require("unreviewed " + name in msg["error"]
                    and "example.org/releases/cmd/batch::TestEntryInventory" in msg["data"]["failed"], tag)
        finally:
            file.write_bytes(old)

    weakened = replacement()
    weakened["assets"][-1]["bindings"].pop(0)
    reject(t, "unguarded", save(t.spec / "unguarded.json", weakened), results, rule=True)

    shared = replacement()
    gate = shared["assets"][-1]
    gate["ports"].append(dict(gate["ports"][0], id="Other"))
    gate["bindings"].extend(dict(x, id="extra_" + x["id"], target="self.Other")
                            for x in copy.deepcopy(gate["bindings"]))
    msg = reject(t, "shared", save(t.spec / "shared.json", shared), results)
    require("check" in msg["error"] and "Other" in msg["error"], "unrelated shared entry rejection")

    restricted = t.out / "restricted"
    restricted.mkdir()
    t.be("restricted-init", "init", t.spec / "no-process.json", repo=restricted)
    reply = reject(t, "no-process", t.spec / "candidate.json", results, repo=restricted, rule=True)
    require("os/exec" in json.dumps(reply["data"]["architecture"]), "missing process effect")

    root = t.runtime("gate") / "be-release-batch"
    lock = root / LOCK[t.language]
    data = lock.read_bytes()
    try:
        lock.write_bytes(data + b"\n")
        reply = reject(t, "runtime", t.spec / "candidate.json", results)
        require("runtime files mismatch" in reply["error"], "unrelated runtime rejection")
    finally:
        lock.write_bytes(data)
    return results


def reject(t, tag, recipe, results, repo=None, rule=False):
    before = t.state(tag + "-before", repo)
    response = t.be(tag, "test", "--draft", "gate", "--from", recipe, "--force", repo=repo, reject=True)
    require(t.state(tag + "-after", repo) == before, f"{tag}: mutation on refusal")
    data = response.get("data") or {}
    if rule:
        require(not data.get("ran") and not data.get("processes") and any(
            x["rule"] == "checked_batch" and x["owner"] == "." and x["at"] == "gate"
            and x["status"] == "reject" for x in data["architecture"]), f"{tag}: wrong refusal stage")
    results[tag] = dict(unchanged=True, root=before["status"]["root"], tool=t.version["sha256"],
                        receipt=digest(t.logs / (tag + ".out")),
                        stage="architecture" if rule else "tests" if data.get("failed") else "projection",
                        candidate=data.get("root"), error=response["error"].splitlines()[0])
    return response
