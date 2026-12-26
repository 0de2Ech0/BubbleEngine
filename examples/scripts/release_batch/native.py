"""Offline projection and native packaging of three reviewed, fixed entry points."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import posixpath
import shutil
import subprocess
import sys
import tarfile
import urllib.request

HERE = Path(__file__).resolve().parent
PACKAGES = json.loads((HERE / "packages.json").read_bytes())
LAYOUTS = ("gate", "internal/cohort/gate")
LOCK = {"python": "requirements.txt", "typescript": "package-lock.json", "rust": "Cargo.lock"}
ENTRY = {"python": "entry.py", "typescript": "entry.mts", "rust": "entry.rs"}


def require(ok, message):
    if not ok:
        raise ValueError(message)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def inventory(root):
    result = {}
    for p in sorted(root.rglob("*")):
        require(not p.is_symlink() and (p.is_file() or p.is_dir()), f"unexpected file {p}")
        if p.is_file() and (root != HERE or "__pycache__" not in p.relative_to(root).parts):
            result[p.relative_to(root).as_posix()] = digest(p)
    return result


def fingerprint(files):
    data = "".join(f"{files[name]}  {name}\n" for name in sorted(files))
    return hashlib.sha256(data.encode()).hexdigest()


def fixed(cache, language):
    pkg = PACKAGES[language]
    file = cache / pkg["file"]
    require(file.is_file() and not file.is_symlink() and digest(file) == pkg["sha256"],
            f"missing or changed {pkg['file']}")
    return file


def fetch(cache, languages):
    cache.mkdir()
    for language in languages:
        pkg = PACKAGES[language]
        with urllib.request.urlopen(pkg["url"], timeout=60) as response:
            data = response.read(4 << 20)
        require(hashlib.sha256(data).hexdigest() == pkg["sha256"], "unexpected archive")
        (cache / pkg["file"]).write_bytes(data)
        print(fixed(cache, language))


def links(language, layout):
    """Map only reviewed declarations. Never search and replace arbitrary user code."""
    require(layout in LAYOUTS, "unknown placement")
    rel = posixpath.relpath("rules", layout)
    if language == "python":
        dots = "." * (len(layout.split("/")) + 1)
        return {"from be_policy import accepted": f"from {dots}rules.policy import accepted",
                "from be_contract import Decision": "from releasekit.rules.contract import Decision"}
    if language == "typescript":
        return {f'"be:{name}"': f'"{rel}/{name}.mts"' for name in ("policy", "contract")}
    return {'"be:policy"': f'"{rel}/policy.rs"'}


def translate(data, changes, reverse=False):
    for key, value in changes.items():
        old, new = (value, key) if reverse else (key, value)
        a, b = old.encode(), new.encode()
        require(data.count(a) == 1 and b not in data, f"missing or ambiguous import {old}")
        data = data.replace(a, b)
    return data


def project(sources, language, layout, folder):
    entry = ENTRY[language]
    kit = folder / "releasekit"
    target = kit / layout
    rules = kit / "rules"
    target.mkdir(parents=True)
    rules.mkdir()
    if language == "python":
        for package in [kit, rules, target, *[p for p in target.parents if p.is_relative_to(kit) and p != kit]]:
            (package / "__init__.py").touch()
    for src in sources.iterdir():
        if src.name == entry:
            data = src.read_bytes()
            mapping = links(language, layout)
            (target / entry).write_bytes(translate(data, mapping))
            require(translate((target / entry).read_bytes(), mapping, True) == data, "lossy projection")
        elif src.name == "Cargo.toml":
            mapping = {"be:entry": f"releasekit/{layout}/{entry}"}
            data = translate(src.read_bytes(), mapping)
            require(translate(data, mapping, True) == src.read_bytes(), "lossy crate projection")
            (folder / src.name).write_bytes(data)
        elif src.name == LOCK[language] or src.name == "package.json":
            shutil.copyfile(src, folder / src.name)
        elif src.name in ("minimum.txt", "policy.py", "contract.py", "policy.mts", "contract.mts", "policy.rs"):
            shutil.copyfile(src, rules / src.name)
        elif src.name not in ("runtime.json", "dependency.json"):
            raise ValueError(f"unknown source {src.name}")
    return target / entry


def invoke(folder, *args, **overrides):
    # The cache is prepared separately. No registry or dependency scripts in this step.
    proc = subprocess.run(args, cwd=folder, capture_output=True, timeout=240,
                          env=dict(os.environ, CARGO_NET_OFFLINE="true", PIP_DISABLE_PIP_VERSION_CHECK="1", **overrides))
    require(proc.returncode == 0, f"{args[0]}: {proc.stderr.decode(errors='replace')[-1400:]}")
    return proc.stdout.decode().strip()


def crate(package, folder):
    with tarfile.open(package) as tar:
        for item in tar:
            parts = item.name.split("/")
            require(parts[0] == "semver-1.0.26" and all(p not in ("", ".", "..") for p in parts)
                    and "\\" not in item.name and ":" not in item.name and item.isfile(), item.name)
            file = folder.joinpath(*parts)
            file.parent.mkdir(exist_ok=True, parents=True)
            with tar.extractfile(item) as src, file.open("xb") as out:
                shutil.copyfileobj(src, out)


def prepare(sources, language, layout, base, cache):
    """Produce an independent worker kit. Keep compiler caches outside its file list."""
    package = fixed(cache, language)
    require(json.loads((sources / "dependency.json").read_bytes()) == PACKAGES[language],
            "dependency lock mismatch")
    folder = base / "be-release-batch"
    entry = project(sources, language, layout, folder)
    require(digest(folder / LOCK[language]) == digest(HERE / language / LOCK[language]), "lock mismatch")
    if language == "python":
        name = "python.exe" if os.name == "nt" else "python3"
        program = Path(sys.executable)
        require(shutil.which(name) and Path(shutil.which(name)).samefile(program),
                f"run with {name} from PATH")
        # A pure wheel is importable as-is. Installing its unrelated CLI can
        # create timestamped launchers, changing the worker on every build.
        wheels = base / "wheels"
        invoke(folder, program, "-m", "pip", "download", "--no-index", "--only-binary=:all:", "--no-deps",
               "--require-hashes", "--find-links", cache, "--dest", wheels, "-r", LOCK[language])
        shutil.copyfile(fixed(wheels, language), folder / "semver.whl")
        tool = platform.python_version()
    elif language == "typescript":
        program = Path(shutil.which("node") or "missing-node")
        name = program.name
        tool = invoke(folder, program, "--version")
        require(int(tool.split(".")[0][1:]) >= 24, "Node.js 24+ required")
        shutil.copyfile(package, folder / package.name)
        npm = shutil.which("npm.cmd" if os.name == "nt" else "npm")
        require(npm, "npm required")
        invoke(folder, npm, "ci", "--offline", "--ignore-scripts", "--no-audit", "--no-fund", "--no-bin-links")
        invoke(folder, program, "--check", entry)
    else:
        crate(package, folder)
        tool = invoke(folder, "rustc", "--version") + " / " + invoke(folder, "cargo", "--version")
        target = base / "build"
        options = {}
        if "host: x86_64-pc-windows-gnu" in invoke(folder, "rustc", "-vV"):
            options["RUSTFLAGS"] = "-C link-self-contained=yes -C link-arg=-Wl,--no-insert-timestamp"
        invoke(folder, "cargo", "build", "--offline", "--locked", "--release", "--target-dir", target, **options)
        name = "release-batch.exe" if os.name == "nt" else "release-batch"
        program = folder / name
        shutil.copy2(target / "release" / name, program)
    require(digest(folder / LOCK[language]) == digest(sources / LOCK[language]), "native lock changed")
    return dict(language=language, layout=layout, tool=tool, name=name, executable=digest(program),
                tree=fingerprint(inventory(folder)), entry=digest(entry), lock=digest(folder / LOCK[language]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Download the reviewed dependency archives into a new cache.")
    parser.add_argument("cache", type=Path)
    parser.add_argument("--language", choices=PACKAGES)
    args = parser.parse_args()
    fetch(args.cache, [args.language] if args.language else PACKAGES)
