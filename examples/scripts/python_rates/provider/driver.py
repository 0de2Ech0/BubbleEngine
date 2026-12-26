"""Appended to the reviewed tariff by the host. No importable business port here."""
import json
import sys


def _serve():
    if sys.implementation.name != "cpython" or sys.version_info < (3, 10):
        return 71
    try:
        raw = sys.stdin.buffer.read(129)
        if len(raw) > 128:
            return 65
        request = json.loads(raw)
        if type(request) is not list or len(request) != 3:
            return 65
        region, grams, ready = request
        if (type(region) is not int or type(grams) is not int or type(ready) is not bool
                or not 0 <= region < 2**31 or not 1 <= grams <= 50000):
            return 65
    except ValueError:
        return 65

    try:
        cents, tag = _charge(region, grams, ready)
    except Exception:
        return 70
    if (type(cents) is not int or not -(2**31) <= cents < 2**31
            or type(tag) is not str or not tag.isascii() or not tag.isidentifier() or len(tag) > 32):
        return 66
    sys.stdout.buffer.write(f"{cents} {tag}\n".encode("ascii"))
    return 0


if __name__ == "__main__":
    sys.exit(_serve())
