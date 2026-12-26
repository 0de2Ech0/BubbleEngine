"""Check the exact reviewed export and count real calls independently of the child."""
import json
import os
import re

from boundary import HERE, inspect_tariff, inventory, require, save

# Frozen outside the provider. Amounts are cents and weights are grams.
CASES = [(0, 1, 20, "ok"), (0, 350, 23, "ok"), (0, 50000, 520, "ok"),
         (0, 0, 0, "weight"), (0, -1, 0, "weight"), (0, 50001, 0, "weight"),
         (6, 12, 7, "no_route"), (6, 50001, 0, "weight")]


def mapping(view, export, approved, dual):
    """Locate the known generator's wrappers only after checking all their bytes."""
    south = export / "south"
    require(inventory(south) == approved, "south export no longer matches the consumer's inventory")
    tariff = inspect_tariff(south / "tariff.py")
    lines = (south / "zz_bubble.go").read_text(encoding="utf-8").splitlines()
    entries = ["Rate", "Express"] if dual else ["Rate"]
    ports = [r["port"] for r in view["facts"] if r["kind"] == "port" and r["at"] == "south"]
    require(sorted(ports) == sorted(entries), f"unaccounted south ports {ports}")
    checks = [f for f in view["architecture"] if f["owner"] == "." and f["rule"] == "checked_rates"]
    require({f["port"] for f in checks if f["status"] == "pass"} == set(entries), "missing BE entry rule")
    result = {}
    for name in entries:
        binding, = [r for r in view["facts"] if r["kind"] == "binding" and r["at"] == "south"
                    and r["owner"] == "south" and r["port"] == name and r["phase"] == "before"
                    and r["check"] == "minimum/1" and r["want"] == "1" and r["probe"].startswith("watch@")]
        start, = [i for i, line in enumerate(lines) if line.startswith(f"func {name}(")]
        end = lines.index("}", start)
        test, = [i for i in range(start, end) if ".Before(a0, a1)" in lines[i]]
        call, = [i for i in range(start, end) if f":= {name.lower()}(a0, a1)" in lines[i]]
        require(test < call and "if observed < 1 {" in lines[test + 1], f"bad wrapper order on {name}")
        result[name] = dict(wrapper="south/zz_bubble.go", line=start + 1, guardLine=test + 1,
                            callLine=call + 1, observer=binding["probe"], rule=binding["id"],
                            implementation=name.lower(), dispatch=["quote", "exchange", "_charge"])
    require(len({e["observer"] for e in result.values()}) == 1, "different observer selections")
    sites = {}
    for function in ["quote", "exchange", *(name.lower() for name in entries)]:
        filename = "south/express.go" if function == "express" else "south/rate.go"
        body = (export / filename).read_text(encoding="utf-8").splitlines()
        at, = [i for i, line in enumerate(body, 1) if line.startswith("func " + function + "(")]
        sites[function] = dict(file=filename, line=at)
    driver = (south / "driver.py").read_text(encoding="utf-8").splitlines()
    charge, = [i for i, line in enumerate(driver, 1) if "= _charge(region, grams, ready)" in line]
    return dict(root=view["root"], tariff=tariff, entries=result, files=approved,
                go=sites, driver=dict(file="south/driver.py", callLine=charge))


def observe(run, export, coverage):
    entries = coverage["entries"]
    result = {}
    out = run.out / "probes"
    out.mkdir()
    template = (HERE / "probe/observe_test.go").read_text(encoding="utf-8")
    # The reviewed Go functions all start with an executable statement on the next line.
    markers = {name: f"example.org/rates/{site['file']}:{site['line']+1}."
               for name, site in coverage["go"].items()}
    # Try the second public API even in the single-port build. The external
    # caller must fail to compile specifically because Express is absent.
    for entry in ("Rate", "Express"):
        folder = out / entry
        folder.mkdir()
        source = folder / "probe_test.go"
        source.write_text(template.replace("south.Rate(", f"south.{entry}("), encoding="utf-8", newline="\n")
        overlay = folder / "overlay.json"
        virtual = export / "south/observe_test.go"
        require(not virtual.exists(), "conflicting probe path")
        save(overlay, {"Replace": {str(virtual): str(source)}})
        binary = folder / ("probe.exe" if os.name == "nt" else "probe")
        args = ["go", "test", "-c", "-covermode=count", "-overlay=" + str(overlay), "-o", binary, "./south"]
        if entry not in entries:
            raw = run.call("absent-" + entry, export, *args, expect=1)
            detail = raw + (run.logs / ("absent-" + entry + ".err")).read_bytes()
            require(b"undefined: south.Express" in detail and not binary.exists(),
                    "expected an unreachable second entry")
            continue
        run.call("compile-" + entry, export, *args)
        observed = []
        for i, (region, grams, cents, code) in enumerate(CASES):
            profile = folder / f"{i}.txt"
            sample = dict(region=region, grams=grams, cents=cents, code=code, rule=entries[entry]["rule"])
            raw = run.call(f"{entry}-{i}", export, binary, "-test.run=^TestOneCall$", "-test.v",
                           "-test.coverprofile=" + str(profile), SAMPLE=json.dumps(sample))
            (value, kind), = re.findall(r"observed (-?\d+) (\w+)", raw.decode())
            require((int(value), kind) == (cents, code), f"{entry}{region, grams}: unexpected observation")
            rows = profile.read_text(encoding="utf-8").splitlines()
            require(rows[0] == "mode: count", "need exact call counts")
            counts = {}
            for name, marker in markers.items():
                block, = [r for r in rows if r.startswith(marker)]
                counts[name] = int(block.split()[-1])
                want = int(code != "weight" and name in {entry.lower(), "quote", "exchange"})
                require(counts[name] == want, f"{entry}{region, grams}: expected {want} {name} calls, got {counts}")
            observed.append(dict(region=region, grams=grams, cents=int(value), code=kind, calls=counts))
        result[entry] = observed
    return result
