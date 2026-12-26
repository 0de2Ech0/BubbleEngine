"""Common checks for recorded BE commands and selected snapshot bytes."""
import json
import subprocess


def require(condition, detail):
    if not condition:
        raise ValueError(detail)


def read(path):
    return json.loads(path.read_bytes())


def receipt(folder, tag, ok=True):
    doc = read(folder / "logs" / (tag + ".out"))
    require(doc["schema"] == 1 and doc["ok"] is ok, tag)
    return doc["data"] if ok else doc


def snapshot(tool, file, expected):
    # Read the selected bytes with this BE. A recorded view alone cannot identify them.
    raw = subprocess.check_output([tool, "view", "--snapshot", file], cwd=file.parent, timeout=120)
    record = json.loads(raw)
    require(record["ok"] is True and record["schema"] == 1 and record["data"]["root"] == expected, file)
    return record["data"]
