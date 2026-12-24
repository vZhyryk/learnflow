"""Fails when a branch edits an applied migration or adds one without updating the schema mirrors.

A migration that already exists in the base branch counts as applied: only its whitespace may change.
"""

import argparse
import sys
from collections.abc import Sequence

from utils import git

MIGRATIONS_DIR = "backend/migrations/"

# Files that describe the whole schema and must change together with a new migration.
MIRRORS = (
    "infrastructure/postgres/init/init.sql",
    "infrastructure/postgres/init/explain_init.sql",
    "docs/DATABASE_SCHEMA.dbml",
)

ADDED = "A"
MODIFIED = "M"


def changed_files(spec: str) -> dict[str, str]:
    """Returns {path: git status letter} for the files changed in spec."""
    output = git("diff", "--name-status", "--no-renames", "-z", spec)
    # The output alternates: status, path, status, path, ...
    fields = output.split("\0")
    statuses = fields[0::2]
    paths = fields[1::2]
    return dict(zip(paths, statuses))


def is_migration(path: str) -> bool:
    return path.startswith(MIGRATIONS_DIR) and path.endswith(".sql")


def only_whitespace_changed(spec: str, path: str) -> bool:
    diff = git("diff", "-w", "--ignore-blank-lines", spec, "--", path)
    has_changed_block = "\n@@" in diff
    return not has_changed_block


def check(base: str, head: str = "HEAD") -> list[str]:
    """Returns the list of problems; an empty list means the branch is fine."""
    spec = f"{base}...{head}"
    changes = changed_files(spec)

    problems: list[str] = []
    has_new_migration = False

    for path, status in changes.items():
        if not is_migration(path):
            continue

        if status == ADDED:
            if path.endswith(".up.sql"):
                has_new_migration = True
            continue

        if status == MODIFIED and only_whitespace_changed(spec, path):
            continue

        problems.append(f"applied migration changed: {path}")

    if has_new_migration:
        for mirror in MIRRORS:
            if mirror not in changes:
                problems.append(f"new migration, mirror not updated: {mirror}")

    return problems


def main(argv: Sequence[str] | None = None) -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--base", default="origin/main")
    args = parser.parse_args(argv)

    problems = check(args.base)
    for problem in problems:
        # GitHub Actions shows "::error::" lines in the run summary.
        print(f"::error::{problem}")

    if problems:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
