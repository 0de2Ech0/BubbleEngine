from importlib.resources import files
from semver import Version

MINIMUM = Version.parse(files(__package__).joinpath("minimum.txt").read_text("ascii").strip())


def accepted(version: str) -> bool:
    return Version.parse(version) >= MINIMUM
