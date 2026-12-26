"""Replay offline delivery on synthetic shipping libraries. Python 3.10+."""
from pathlib import Path
import argparse
import json
import platform
import sys

from demo import ROOT, be, build, digest, executable, read, require, run, save


class Library:
    def __init__(self, tool, path):
        self.tool, self.path = tool, path

    def call(self, *args, **kwargs):
        return be(self.tool, self.path, *args, **kwargs)

    def state(self):
        work = {p.relative_to(self.path).as_posix(): digest(p) for p in sorted(self.path.rglob("*"))
                if ".bubble" not in p.relative_to(self.path).parts and p.is_file()}
        return dict(status=self.call("status", "--files"), history=self.call("history"), files=work,
                    deliveries=self.call("deliveries"), refs=self.call("releases")["versions"])

    def publish(self, site, amount):
        source = self.path / site / "shipping.go"
        data = source.read_bytes()
        for value in (3000, 2800):
            needle = f"amount >= {value}".encode()
            if data.count(needle) == 1:
                source.write_bytes(data.replace(needle, f"amount >= {amount}".encode()))
                break
        else:
            raise RuntimeError(f"{site}: expected one editable threshold")
        before = self.call("inspect", site)["ref"]
        self.call("test", "--draft", site)
        candidate = self.call("publish", site, "--preview")
        publication = self.call("publish", site)
        require(before == self.call("inspect", site)["ref"] and before != publication["ref"] == candidate["ref"],
                "publishing moved or lost the selection")
        return publication["ref"]

    def adopt(self, site, ref):
        choice = site + "=" + ref
        preview = self.call("adopt", choice, "--preview")
        require(not any(preview.get(k) for k in ("blocked", "lost", "withdrawals")), "unexpected withdrawal")
        selected = self.call("adopt", choice)
        require(selected["root"] == preview["candidate"] and self.call("inspect", site)["ref"] == ref,
                "selected another candidate")
        return selected["root"]


def confirm_pair(source, dest, folder, base, packet, sent, approved):
    second = Library(source.tool, folder / "C")
    second.path.mkdir()
    second.call("init", ROOT / "examples/projects/shipping/bubble.json")
    other_base = folder / "other.base.json"
    second.call("baseline", other_base, "--all")
    other_packet = folder / "other.bundle.json"
    offer = ["bundle", other_base, "--target", sent["manifest"]["target"], "--history", "1:2", "--all"]
    expected = source.call(*offer)
    other = source.call(*offer, "--out", other_packet, "--confirm", expected["confirm"])
    args = [sys.executable, "-B", ROOT / "examples/scripts/receive.py", "--be", source.tool,
            "--library", "B", dest.path, base, packet, sent["manifest"]["source"], sent["sha256"],
            "--library", "C", second.path, other_base, other_packet, other["manifest"]["source"], other["sha256"]]
    plan = json.loads(run(folder, *args))["libraries"]
    require(plan["B"]["data"]["confirm"] == approved, "inconsistent preview")
    args.extend(["--confirm", "B", approved, "--confirm", "C", plan["C"]["data"]["confirm"]])
    draft = second.path / "concurrent.txt"
    with draft.open("xb") as stream:
        stream.write(b"not in the preview")
    before = second.state()
    result = json.loads(run(folder, *args, expect=3))["libraries"]
    save(folder / "partial.json", result)
    require(result["B"]["ok"] and result["B"]["data"]["committed"]
            and not result["C"]["ok"] and "local files changed" in result["C"]["error"]
            and second.state() == before, "library failure was not isolated")
    complete = dest.state()
    draft.unlink()
    retry = json.loads(run(folder, *args, *result["C"]["retry"]))["libraries"]
    save(folder / "retry.json", retry)
    require(set(retry) == {"C"} and retry["C"]["data"]["committed"] and dest.state() == complete
            and len(second.call("deliveries")) == 1, "retry did not address C alone")
    return result["B"]


def ship(source, dest, folder, label, first, last, *, exercise=False):
    base = folder / (label + ".base.json")
    packet = folder / (label + ".bundle.json")
    manifest = dest.call("baseline", base, "--all")
    root = source.call("status")["root"]
    offer = ["bundle", base, "--target", root, "--history", f"{first}:{last}"]
    if exercise:
        source.call(*offer, "--allow", root, refusal=("sharing scope",), receipt=folder / "scope-error.json")
        require(read(folder / "scope-error.json")["data"]["unauthorized"], "no authorization gap reported")
    offer.append("--all")
    planned = source.call(*offer, receipt=folder / (label + ".offer.json"))
    require(not packet.exists() and planned["preview"], "preview wrote output")
    sent = source.call(*offer, "--out", packet, "--confirm", planned["confirm"])
    require(sent["manifest"]["baseline"] == manifest["sha256"] == digest(base)
            and digest(packet) == planned["sha256"] == sent["sha256"]
            and sent["bytes"] == packet.stat().st_size, "sender did not bind the bytes")

    # Both machines are local for the demo. For a real transfer obtain this
    # source ID and digest through an independent, trusted channel.
    source_id, sha = sent["manifest"]["source"], sent["sha256"]
    verify = ["--from", source_id, "--sha256", sha]
    receive = ["receive", base, packet, *verify]
    before = dest.state()
    if exercise:
        unpinned = dest.call("receive", base, packet)
        require(unpinned["consistent"] and unpinned["trust"] == "unpinned" and not unpinned.get("confirm"),
                "content check implied sender trust")
        mirror = folder / "unrelated.base.json"
        dest.call("baseline", mirror, "--empty")
        dest.call("receive", mirror, packet, *verify, refusal=("different baseline",))
        for suffix, raw, reason in (("cut", packet.read_bytes()[:-7], "invalid"),
                                    ("changed", packet.read_bytes().replace(b"be/bundle", b"be/damage", 1),
                                     "unsupported")):
            damaged = folder / (label + "." + suffix)
            damaged.write_bytes(raw)
            dest.call("receive", base, damaged, *verify, refusal=(reason,))
        dest.call("receive", base, packet, "--from", source_id, "--sha256", "0" * 64,
                  refusal=("unexpected sender",))
        require(dest.state() == before, "invalid package changed receiver")
    preview = dest.call(*receive, receipt=folder / (label + ".preview.json"))
    require(preview["preview"] and preview["consistent"] and preview["trust"] == "pinned"
            and dest.state() == before, "cancelled preview changed receiver")
    confirm = [*receive, "--confirm", preview["confirm"]]
    if exercise:
        temp = dest.path / "intervening.txt"
        with temp.open("xb") as stream:
            stream.write(b"independent local edit\n")
        changed = dest.state()
        dest.call(*confirm, refusal=("local files changed",))
        require(dest.state() == changed, "intervening edit lost")
        temp.unlink()
        require(dest.state() == before, "failed confirmation changed state")
    receipt = folder / (label + ".receipt.json")
    if exercise:
        pair = confirm_pair(source, dest, folder, base, packet, sent, preview["confirm"])
        save(receipt, pair)
        accepted = pair["data"]
    else:
        accepted = dest.call(*confirm, receipt=receipt)
    after = dest.state()
    require(accepted["committed"] and after["history"] == before["history"]
            and after["status"]["root"] == before["status"]["root"] and after["files"] == before["files"]
            and len(after["deliveries"]) == 1 + len(before["deliveries"] or []), "receive adopted a selection")
    again = dest.call(*confirm)
    require(again["duplicate"] and again["receipt"] == accepted["receipt"] and dest.state() == after,
            "duplicate delivery changed receiver")
    return dict(objects=len(accepted["new"] or []), reused=len(accepted["reused"] or []),
                operations=accepted["newOperations"], bytes=sent["bytes"], files=sent["files"],
                objectBytes=sent["objectBytes"], baselineBytes=base.stat().st_size, source=source_id,
                receipt=accepted["receipt"], forks=accepted.get("forks", []), replay="unchanged")


def align_documents(copy, writer):
    """The 0.6 writer did not generate position documents. Repair only a restored copy."""
    prior = copy.state()
    if prior["status"] == writer:
        return []
    files = copy.call("view")["files"]
    docs = {name: dict(slot=f["owner"], sha256=f["sha256"]) for name, f in files.items()
            if f["generated"] and name.endswith("_doc.md") and name not in prior["files"]}
    require(docs and not writer["files"]["missing"] and prior["status"] ==
            dict(writer, files=dict(writer["files"], missing=sorted(docs))), "unexpected writer difference")
    plan = copy.call("repair-docs", "--preview")
    require(plan["preview"] and plan["root"] == writer["root"] and plan["generated"] == docs
            and copy.state() == prior, "unexpected document preview")
    applied = copy.call("repair-docs", "--expect", plan["digest"])
    expected = prior["files"] | {k: v["sha256"] for k, v in docs.items()}
    require(applied == dict(plan, preview=False) and copy.state() == dict(prior, status=writer, files=expected),
            "document repair changed other files, history or selection")
    return sorted(docs)


def replay(folder, tool, previous):
    recipe = ROOT / "examples/projects/shipping"
    a, b, branch, full = [Library(tool, folder / name) for name in ("A", "B", "fork", "restored")]
    origin = Library(previous, folder / "original")
    for item in (origin, b):
        item.path.mkdir()
        item.call("init", recipe / "bubble.json")
    require(origin.call("history")[0]["op"] != b.call("history")[0]["op"], "expected independent origins")
    initial = origin.call("status")["root"]
    old = origin.call("inspect", "north")["ref"]
    reader = Library(tool, origin.path)
    seed = folder / "early.json"
    first = reader.call("backup", seed)
    be(tool, folder, "restore", seed, branch.path, "--sha256", first["sha256"])
    require(branch.state() == reader.state(), "early restore changed library")
    repaired = align_documents(branch, origin.call("status", "--files"))

    # A new reader backs up the old working format, including an unused
    # release, a modified source and a private extra. Keep the original.
    (origin.path / "本机草稿.txt").write_bytes(b"private\r\n")
    unused = origin.publish("north", 2800)
    current = origin.call("status", "--files")
    events = origin.call("history")
    source = folder / "original.json"
    saved = reader.call("backup", source)
    be(tool, folder, "restore", source, a.path, "--sha256", saved["sha256"])
    require(a.state() == reader.state() and a.call("history") == events,
            "old library or unselected release changed on restore")
    require(align_documents(a, current) == repaired and a.call("status", "--files") == current,
            "inconsistent document migration")
    upgrade = dict(writer=origin.call("version"), reader=a.call("version"), archive=saved["sha256"],
                   root=initial, unused=unused, documents=repaired, operations=[entry["op"] for entry in events])
    one = ship(a, b, folder, "unused", 1, 2, exercise=True)
    require(one["objects"] == 1 and one["reused"] > 0 and b.call("inspect", "north")["ref"] == old
            and not (b.path / "本机草稿.txt").exists(), "wrong shared-dependency delta")
    next_ref = a.publish("north", 2500)
    chosen = a.adopt("north", next_ref)
    two = ship(a, b, folder, "selected", 3, 4)
    require(b.call("status")["root"] == initial and b.adopt("north", next_ref) == chosen, "adoption mismatch")
    require(a.adopt("north", old) == initial, "sender rollback failed")
    three = ship(a, b, folder, "choice", 5, 5)
    require(three["objects"] == 0 and len(three["operations"]) == 1, "pure selection was lost")
    require(b.call("status")["root"] == chosen and b.adopt("north", old) == initial,
            "pure selection should need explicit adoption")

    complete = folder / "private.json"
    saved = a.call("backup", complete)
    inspected = be(tool, folder, "archive", complete, "--sha256", saved["sha256"])
    require(inspected["manifest"] == saved["manifest"], "archive inventory drift")
    restore = be(tool, folder, "restore", complete, full.path, "--sha256", saved["sha256"])
    require(restore["restored"] and not restore["reverified"] and not restore.get("hostDifferences"),
            "unexpected authority or export difference")
    fresh = full.call("test")
    require(not fresh.get("reused") and set(fresh["required"]) <= set(fresh["passed"]), "imported a cache hit")
    require(full.state() == a.state(), "private archive changed the library")

    def refs(lib):
        return {v["ref"] for v in lib.call("releases")["versions"]}

    require(refs(full) == refs(b) and unused in refs(b), "full and delta libraries disagree")
    operations = [h["op"] for h in full.call("history")]
    require(operations == one["operations"] + two["operations"] + three["operations"], "wrong origins")
    native = []
    for label, lib in (("full", full), ("incremental", b)):
        snap = folder / (label + ".bubble")
        lib.call("snapshot", snap)
        out = folder / (label + "-export")
        lib.call("export", out)
        run(out, "go", "test", "-count=1", "./...")
        native.append((digest(snap), {p.relative_to(out).as_posix(): digest(p) for p in out.rglob("*") if p.is_file()}))
    require(native[0] == native[1] and native[0][1], "snapshot or export mismatch")

    # A local promise must reject a version that was already admitted to storage.
    b.adopt("north", next_ref)
    b.call("bind", ".", recipe / "free.json")
    hold = b.state()
    b.call("adopt", "north=" + unused, "--preview")
    b.call("adopt", "north=" + unused, refusal=("free2700", "expected 0, got 500"),
           receipt=folder / "refused-adoption.json")
    require(b.state() == hold and unused in refs(b), "refusal changed choice, source files or inbox")
    b.call("unbind", ".", "free2700")
    require(b.adopt("north", old) == initial, "rollback after expiration failed")

    branch.publish("north", 2900)
    fork = ship(branch, b, folder, "forked", 2, 2)
    require(len(fork["forks"]) == 1 and fork["forks"][0]["existing"] == one["operations"][1],
            "sibling operation mistaken for a continuation")
    south = b.publish("south", 2600)
    target = b.adopt("south", south)
    reverse = ship(b, a, folder, "reverse", 1, len(b.call("history")))
    require(a.call("status")["root"] == initial and a.adopt("south", south) == target, "reverse delivery failed")
    forced = a.call("test", "--force")
    require(not forced.get("reused") and set(forced["required"]) <= set(forced["passed"]), "incomplete force")
    require(origin.call("history") == events and origin.call("status", "--files") == current
            and digest(source) == upgrade["archive"], "original library or archive changed")
    return dict(root=initial, upgrade=upgrade, complete=dict(objects=len(refs(full)), operations=operations,
                bytes=saved["bytes"], exportedFiles=len(native[0][1]), snapshot=native[0][0]),
                increments=[one, two, three], refused=unused, fork=fork, reverse=reverse, final=target)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path, help="new directory outside checkout")
    parser.add_argument("--be", type=Path, help="already built candidate")
    parser.add_argument("--previous-be", type=Path, help="trusted format-2 writer, e.g. 0.6.0-beta.1")
    opts = parser.parse_args()
    folder = opts.directory.resolve()
    require(not folder.is_relative_to(ROOT), "use a new path outside the checkout")
    folder.mkdir()
    tool = opts.be.resolve() if opts.be else build(ROOT / "engine", folder / executable("be"))
    result = dict(ok=False, platform=platform.platform(), version=be(tool, folder, "version"))
    try:
        result.update(replay(folder, tool, opts.previous_be.resolve() if opts.previous_be else tool))
        result["ok"] = True
    except Exception as exc:
        result["failure"] = str(exc)
        raise
    finally:
        print(save(folder / "result.json", result))


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf8")
    main()
