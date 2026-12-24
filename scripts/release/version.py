"""Map a Git release tag to an exact, OCI-compatible SemVer tag."""
import re
import sys

NUMBER = r"(?:0|[1-9][0-9]*)"
IDENTIFIER = rf"(?:{NUMBER}|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"
TAG = re.compile(rf"v{NUMBER}\.{NUMBER}\.{NUMBER}(?:-{IDENTIFIER}(?:\.{IDENTIFIER})*)?")


def version(tag):
    # '+' is not legal in an OCI tag. Never strip metadata and risk a collision.
    if len(tag) > 129 or not TAG.fullmatch(tag):
        raise ValueError("Expected vMAJOR.MINOR.PATCH with optional -prerelease, no build metadata")
    return tag[1:]


if __name__ == "__main__":
    try:
        print(version(sys.argv[1]))
    except ValueError as error:
        sys.exit(str(error))
