"""Exercise the Go adapter with two layouts of the same library in a foreign module."""
import hashlib
import json
import os
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]

BILL = b'''package bill
import (
    _ "embed"
    u "example.org/lib/unit" // example.org/lib/unit
)
//go:embed assets/label
var label string
const original = "example.org/lib/unit"
func Label() string { return u.Amount + label }
'''

TEST = b'''package bill_test
import (
    _ "embed"
    "testing"
    b `example.org/lib/bill`
)
//go:embed testdata/expected
var want string
func TestLabel(t *testing.T) {
    if got := b.Label(); got != want { t.Fatal(got) }
}
'''


def check(out, tool, cli, run, require):
    out.mkdir()
    lib = out / "lib"
    version, = (s for s in (ROOT / "engine/go.mod").read_bytes().splitlines() if s.startswith(b"go "))
    checksum = b"example.org/unused v1.0.0 h1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=\n"
    for name, data in {
        "go.mod": b"module example.org/lib\n\n" + version + b"\n",
        "go.sum": checksum,
        "unit/unit.go": b'package unit\nconst Amount = "50"\n',
        "bill/bill.go": BILL,
        "bill/bill_test.go": TEST,
        "bill/assets/label": b"kg",
        "bill/testdata/expected": b"50kg",
    }.items():
        f = lib / name
        f.parent.mkdir(parents=True, exist_ok=True)
        f.write_bytes(data)

    def be(project, name, *args):
        return cli(tool, project, name, *args)["data"]

    def install(repo, label, name):
        flags = ("import", ".", "--id", name, "--portable")
        preview = be(repo, label + "-preview", *flags, "--preview")
        actual = be(repo, label, *flags, "--expect", preview["digest"])
        require(actual["root"] == preview["root"], label)
        return actual["root"]

    def change(project, name, *args):
        plan = out / (name + ".proposal")
        be(project, name + "-plan", "plan", *args, "--out", plan)
        review = be(project, name + "-review", "change", plan, "--preview")
        require(not review.get("blocked") and not review.get("withdrawals"), name)
        result = be(project, name, "change", plan, "--confirm", review["digest"])
        require(review["candidate"] == result["root"], name)
        return result

    def positions(view):
        return {item["slot"]: item["ref"] for item in view["positions"]}

    # The public API and the implementation are shared. Changing a single
    # consumer's provider only changes the parent and the generated wire.
    shop = out / "shipping"
    shop.mkdir()
    baseline = be(shop, "shipping", "init", ROOT / "examples/projects/shipping/bubble.json")["root"]
    plan = be(shop, "pack-preview", "publish", ".", "--portable", "--preview")
    packed = be(shop, "pack", "publish", ".", "--portable")
    require(packed["ref"] == plan["candidate"] and packed["root"] == baseline, "pack moved selection")
    change(shop, "packed", "--portable", packed["ref"])
    selected = positions(be(shop, "offers", "view"))
    implicit, explicit = out / "implicit.proposal", out / "explicit.proposal"
    be(shop, "implicit", "plan", "--relocate", "low=discount", "--out", implicit)
    be(shop, "explicit", "plan", "--relocate", "low=discount:discount", "--out", explicit)
    require(implicit.read_bytes() == explicit.read_bytes(), "equivalent directories produced different proposals")
    conflict = out / "conflict.proposal"
    bad = cli(tool, shop, "conflict", "plan", "--relocate", "south=counter",
              "--relocate", "high=tariff", "--out", conflict, reject=True)
    require("duplicate link edit at ./south.Rate" in bad["error"] and not conflict.exists()
            and be(shop, "unchanged-shop", "status")["root"] == selected["."], "shared wire conflict")
    original = json.loads(run(shop, "go", "run", "./cmd/shop", "2400"))
    change(shop, "rewire", "--link", ".:south.Rate=low.Rate")
    rewired = positions(be(shop, "rewired", "view"))
    new = json.loads(run(shop, "go", "run", "./cmd/shop", "2400"))
    require(original["north"] == new["north"] == new["south"] == 500 and original["south"] == 900
            and selected["north"] == selected["south"] and selected.keys() == rewired.keys()
            and [k for k in selected if selected[k] != rewired[k]] == ["."], "rewiring changed child pins")

    first = install(lib, "intake", "library")
    start = be(lib, "before", "view")
    old = positions(start)
    ref = old["bill"]
    stored = BILL.replace(b'"example.org/lib/unit"', b'"be:library_unit"', 1)
    require((lib / "bill/bill.go").read_bytes() == BILL and
            (lib / "bill/bill_test.go").read_bytes() == TEST and
            hashlib.sha256(stored).hexdigest() == start["sources"][ref]["bill.go"]["sha256"],
            "adapter changed a comment, literal or import spelling")
    be(lib, "first", "snapshot", out / "first.bubble")
    prior = be(lib, "clean", "status", "--files")
    clash = out / "clash.proposal"
    be(lib, "clash-plan", "plan", "--move", "unit=bill", "--out", clash)
    bad = cli(tool, lib, "clash", "change", clash, "--preview", reject=True)
    require("ambiguous logical targets" in bad["error"] and be(lib, "intact", "status", "--files") == prior,
            "invalid layout should be refused without moving the root")

    changed = change(lib, "repackage", "--move", "unit=types/v2", "--relocate", "bill=price:quotes")
    delta = {r["slot"]: r for r in changed["changes"]}
    require(delta["unit"]["kind"] == "moved" and delta["price"]["kind"] == "renamed"
            and delta["price"]["beforeSlot"] == "bill", delta)
    after = be(lib, "after", "view")
    new = positions(after)
    require(first != after["root"] and ref == new["price"] and old["unit"] == new["unit"]
            and start["sources"][ref] == after["sources"][ref], "rehashed a moved component")
    require(after["files"]["quotes/assets/label"]["purpose"] == "asset"
            and after["files"]["quotes/testdata/expected"]["purpose"] == "fixture", "lost asset roles")
    price = lib / "quotes/bill.go"
    projected = BILL.replace(b'"example.org/lib/unit"', b'"example.org/lib/types/v2"', 1)
    require(price.read_bytes() == projected, "unexpected file edits")
    try:
        wrong = projected.replace(b"/types/v2", b"/not_declared", 1)
        price.write_bytes(wrong)
        refused = cli(tool, lib, "undeclared", "test", "--draft", "price", reject=True)
        require("undeclared module import" in refused["error"] and price.read_bytes() == wrong
                and not refused.get("data", {}).get("processes"), "unbound import accepted or overwritten")
    finally:
        price.write_bytes(projected)
    require(be(lib, "unchanged", "status")["root"] == after["root"], "refusal moved the root")
    be(lib, "second", "snapshot", out / "second.bubble")

    host = out / "host"
    (host / "cmd").mkdir(parents=True)
    (host / "empty").mkdir()
    (host / "go.mod").write_bytes(b"module example.net/shop\n\n" + version + b"\n")
    (host / "go.sum").write_bytes(b"")
    (host / "cmd/main.go").write_bytes(b"package main\nfunc main() {}\n")
    (host / "empty/empty.go").write_bytes(b"package empty\n")
    install(host, "host", "store")
    be(host, "west", "mount", "west", out / "first.bubble")
    be(host, "east", "mount", "east", out / "second.bubble")
    entry = out / "entry.go"
    entry.write_bytes(b'package main\nimport ("fmt"; a "example.net/shop/west/bill"; '
                      b'b "example.net/shop/east/quotes")\nfunc main(){fmt.Println(a.Label(), b.Label())}\n')
    change(host, "entry", "--file", "cmd:main.go=" + str(entry),
           "--target", ".:a=west/bill", "--target", ".:b=east/price")
    both = be(host, "mounted", "view")
    entered = positions(both)
    digest = hashlib.sha256(checksum).hexdigest()
    require(entered["west"] == first and entered["east"] == after["root"] and
            all(both["sources"][root]["go.sum"]["sha256"] == digest for root in (first, after["root"]))
            and not any(host.glob("*/go.sum")), "mounted library checksum files must stay in their versions")
    change(host, "nest", "--relocate", "east=west/branch:second")
    view = be(host, "nested", "view")
    mounted = positions(view)
    require(entered["cmd"] == mounted["cmd"] and after["root"] == mounted["west/branch"] and
            ref == mounted["west/bill"] == mounted["west/branch/price"], "rebuilt a pinned component")
    native = out / "native"
    be(host, "native", "export", native)
    require(list(native.rglob("go.mod")) == [native / "go.mod"]
            and list(native.rglob("go.sum")) == [native / "go.sum"] and (native / "go.sum").read_bytes() == b""
            and not (native / ".bubble").exists(),
            "nested module or metadata leaked")
    run(native, "go", "vet", "./...")
    run(native, "go", "test", "-count=1", "./...")
    program = out / ("rates.exe" if os.name == "nt" else "rates")
    run(native, "go", "build", "-o", program, "./cmd")
    elsewhere = out / "elsewhere"
    elsewhere.mkdir()
    result = run(elsewhere, program).strip()
    require(result == "50kg 50kg", result)
    return dict(original=first, moved=after["root"], reused=ref, application=view["root"], output=result,
                rewired=rewired["."], shared=selected["north"])
