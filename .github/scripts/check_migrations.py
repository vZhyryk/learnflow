"""Fails when a branch edits an applied migration or adds one without updating the schema mirrors."""

import argparse
import subprocess
import sys

MIRRORS = (
    "infrastructure/postgres/init/init.sql",
    "infrastructure/postgres/init/explain_init.sql",
    "docs/DATABASE_SCHEMA.dbml",
)


def git(*args):
    return subprocess.run(["git", *args], check=True, capture_output=True, text=True, errors="replace").stdout


def check(base, head="HEAD"):
    """A migration present in base counts as applied: only whitespace may change."""
    spec = f"{base}...{head}"
    entries = git("diff", "--name-status", "--no-renames", "-z", spec).split("\0")
    changes = dict(zip(entries[1::2], entries[0::2]))
    problems, added_up = [], False
    for path, status in changes.items():
        if not (path.startswith("backend/migrations/") and path.endswith(".sql")):
            continue
        if status == "A":
            added_up = added_up or path.endswith(".up.sql")
        elif status != "M" or "\n@@" in git("diff", "-w", "--ignore-blank-lines", spec, "--", path):
            problems.append(f"applied migration changed: {path}")
    if added_up:
        problems += [f"new migration, mirror not updated: {m}" for m in MIRRORS if m not in changes]
    return problems


def main(argv=None):
    parser = argparse.ArgumentParser()
    parser.add_argument("--base", default="origin/main")
    problems = check(parser.parse_args(argv).base)
    for problem in problems:
        print(f"::error::{problem}")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
