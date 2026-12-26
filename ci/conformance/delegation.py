"""Reference rules only. OS isolation requires independent runtime-specific proof."""
import json
from pathlib import Path


def decide(owner, recursive, path, effect, *, granted=True, proof=True):
    if not proof:
        return "unsupported-guarantee"
    if path not in {"order.freight", "order.save", "external.fx", "observer.fx"}:
        return "unknown-path"
    if effect not in {"network", "local"}:
        return "unknown-effect"
    if effect == "local":
        return "allow"
    if path.startswith("observer."):
        return "observer-bypass"
    if path == owner or path.startswith(owner + "."):
        return "offline"
    if path == "external.fx":
        if recursive:
            return "offline"
        if not granted:
            return "ungranted"
    return "allow"


def check():
    matrix = json.loads(Path(__file__).with_name("delegation.json").read_bytes())
    cells = set()
    for owner, recursive, save, fx in matrix["cells"]:
        cells.add((owner, recursive))
        for path, expected in [("order.freight", "offline"), ("order.save", save),
                               ("external.fx", fx)]:
            actual = decide(owner, recursive, path, "network")
            if actual != expected:
                raise ValueError((owner, recursive, path, expected, actual))
    if cells != {(o, r) for o in ("order.freight", "order") for r in (True, False)}:
        raise ValueError("incomplete delegation matrix")
    for case in matrix["probes"]:
        actual = decide("order", False, **case["request"])
        if actual != case["expect"]:
            raise ValueError((case, actual))
    return dict(scope="rule-level-conformance", cells=len(cells), probes=len(matrix["probes"]),
                limitation=__doc__)
