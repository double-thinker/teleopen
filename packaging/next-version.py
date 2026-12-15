"""Choose the next stable patch tag. Rerunning a published commit is a no-op."""
import re
import subprocess


def versions(*args):
    tags = subprocess.check_output(["git", "tag", *args], text=True)
    for tag in tags.splitlines():
        match = re.fullmatch(r"v(\d+)\.(\d+)\.(\d+)", tag)
        if match:
            yield tuple(map(int, match.groups()))


if __name__ == "__main__":
    if not any(versions("--points-at", "HEAD")):
        major, minor, patch = max(versions(), default=(0, 1, 0))
        print(f"version={major}.{minor}.{patch + 1}")
