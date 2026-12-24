"""The git call shared by the CI scripts."""

import subprocess


def git(*args: str) -> str:
    return subprocess.run(
        ["git", *args], check=True, capture_output=True, text=True, errors="replace",
    ).stdout
