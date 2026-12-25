"""Preview several independent deliveries, or confirm specific ones. Python 3.10+."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys


def attempt(tool, library, profile, confirmation):
    name, repo, base, packet, source, sha = library
    args = [tool, "receive", Path(base).resolve(), Path(packet).resolve(), "--from", source, "--sha256", sha]
    env = os.environ.copy()
    env.pop("BE_IDENTITY", None)
    if profile:
        env["BE_IDENTITY"] = str(Path(profile).resolve())
    if confirmation:
        args.extend(["--confirm", confirmation])
    try:
        proc = subprocess.run(args, cwd=repo, env=env, capture_output=True, timeout=900)
        doc = json.loads(proc.stdout)
        if (not isinstance(doc, dict) or doc.get("schema") != 1 or proc.returncode not in (0, 3)
                or doc.get("ok") is not (proc.returncode == 0)):
            raise ValueError(f"unexpected response, exit {proc.returncode}")
    except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
        # Lost replies can include an already committed transaction.
        doc = dict(ok=False, error=str(exc), outcome="unknown")
    if not doc["ok"]:
        doc["retry"] = ["--only", name]
    return doc


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--be", type=Path, required=True, help="trusted executable")
    parser.add_argument("--library", nargs=6, action="append", required=True,
                        metavar=("NAME", "DIR", "BASE", "BUNDLE", "SOURCE", "SHA256"))
    parser.add_argument("--identity", nargs=2, action="append", default=[], metavar=("NAME", "OWNER_PROFILE"))
    parser.add_argument("--confirm", nargs=2, action="append", default=[], metavar=("NAME", "TOKEN"))
    parser.add_argument("--only", action="append", help="retry a named library in isolation")
    opts = parser.parse_args()
    names = {lib[0] for lib in opts.library}
    if len(names) != len(opts.library) or not all(re.fullmatch("[a-zA-Z0-9_][a-zA-Z0-9_.-]*", n) for n in names):
        parser.error("use a distinct short name for each library")
    if len({Path(lib[1]).resolve() for lib in opts.library}) != len(names):
        parser.error("list each destination only once")
    selected = set(opts.only or names)
    if not selected <= names:
        parser.error("unknown --only name")
    for pairs in (opts.identity, opts.confirm):
        if len(dict(pairs)) != len(pairs) or not dict(pairs).keys() <= names or any(not v for _, v in pairs):
            parser.error("expected a known name and a single nonempty value")
    identities, approvals = dict(opts.identity), dict(opts.confirm)
    tool = opts.be.resolve(strict=True)
    results = {lib[0]: attempt(tool, lib, identities.get(lib[0]), approvals.get(lib[0]))
               for lib in opts.library if lib[0] in selected}
    ok = all(doc["ok"] for doc in results.values())
    print(json.dumps(dict(ok=ok, libraries=results), indent=2, ensure_ascii=False))
    return 0 if ok else 3


if __name__ == "__main__":
    sys.stdout.reconfigure(encoding="utf8")
    sys.exit(main())
