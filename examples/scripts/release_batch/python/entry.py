"""Count a prefix of stable releases before the first downgrade."""
import sys
from be_policy import accepted
from be_contract import Decision


def check(limit: int, batch: str) -> Decision:
    if type(limit) is not int or not 1 <= limit <= 64 or type(batch) is not str:
        raise ValueError("invalid batch")
    count = 0
    for version in (batch.split(",") if batch else [])[:limit]:
        if not accepted(version):
            return count, "old"
        count += 1
    return count, "ok"


if __name__ == "__main__":
    print("batch/1", file=sys.stderr)
    print(*check(int(sys.argv[1]), sys.argv[2]))
