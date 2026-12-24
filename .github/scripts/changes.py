"""What the branch changed: which files to review, their diffs and how to pack them into requests."""

import fnmatch
import hashlib
import re

from utils import git

INCLUDE = ("*.go", "*.sql", "*.ts", "*.vue", "*.py", "*.sh", "*.yml", "*.yaml", "*Dockerfile*", "makefile")
EXCLUDE = (
    # tests
    "*_test.go", "*.spec.ts", "*.test.ts", "test_*.py", "*/test_*.py",
    # generated files and schema copies
    "*package-lock.json", "infrastructure/postgres/init/*.sql",
    # secrets
    ".env*", "*/.env*",
)

# Modules that are reviewed together with another one.
AREA_ALIASES = {"events": "worker"}

Patches = dict[str, str]  # path -> diff of that file
Batch = list[tuple[str, str]]  # (path, diff or a part of it) sent in one request


def changed_files(base: str, head: str) -> list[str]:
    output = git("diff", "--name-only", "--no-renames", "-z", f"{base}...{head}")
    return [name for name in output.split("\0") if name]


def allowed(path: str) -> bool:
    """True when the file is of a reviewed type and not explicitly excluded."""
    for pattern in EXCLUDE:
        if fnmatch.fnmatch(path, pattern):
            return False
    for pattern in INCLUDE:
        if fnmatch.fnmatch(path, pattern):
            return True
    return False


def file_patch(base: str, head: str, path: str) -> str:
    """The diff of one file, showing every changed function as a whole."""
    return git(
        "diff",
        "--no-color",
        "--no-renames",
        "-U8",
        "--function-context",
        f"{base}...{head}",
        "--",
        f":(literal){path}",  # "[id].vue" is a file name, not a pattern
    )


def changed_lines(patch: str) -> list[str]:
    """Added and removed lines of a one-file patch, without the file headers."""
    lines: list[str] = []
    inside_hunk = False
    for line in patch.split("\n"):
        if line.startswith("@@"):
            inside_hunk = True
        elif inside_hunk and line.startswith(("+", "-")):
            lines.append(line)
    return lines


def patch_hash(patch: str) -> str:
    """Stays the same while the changed lines do, even if main moves them around."""
    text = "\n".join(changed_lines(patch))
    return hashlib.sha256(text.encode()).hexdigest()[:24]


def split_patch(patch: str, limit: int) -> list[str]:
    """Cuts an oversized patch at hunk borders (inside a hunk only when it must)."""
    if len(patch) <= limit:
        return [patch]

    # The text before the first "@@" is the file header; every part repeats it.
    header, *hunks = re.split(r"(?m)^(?=@@)", patch)
    room = max(limit - len(header), 1)

    parts: list[str] = []
    current = ""
    for hunk in hunks:
        for start in range(0, len(hunk), room):
            chunk = hunk[start:start + room]
            if current and len(current) + len(chunk) > room:
                parts.append(header + current)
                current = ""
            current += chunk
    if current:
        parts.append(header + current)

    return parts or [patch[:limit]]


def area(path: str) -> str:
    """The backend module of a file, or its top-level part of the repository."""
    parts = path.split("/")
    if parts[:2] == ["backend", "internal"] and len(parts) > 3:
        module = parts[2]
        return AREA_ALIASES.get(module, module)
    if path.startswith("backend/migrations/"):
        return "migrations"
    if parts[0] in ("backend", "frontend"):
        return parts[0]
    return "other"


def size_of(batch: Batch) -> int:
    return sum(len(part) for _, part in batch)


def group_by_area(patches: Patches, limit: int) -> list[Batch]:
    groups: dict[str, Batch] = {}
    for path in sorted(patches, key=lambda p: (area(p), p)):
        group = groups.setdefault(area(path), [])
        for part in split_patch(patches[path], limit):
            group.append((path, part))
    return list(groups.values())


def make_batches(patches: Patches, limit: int) -> list[Batch]:
    """Packs the patches into requests; an area that fits into one request is never split between two."""
    batches: list[Batch] = []
    current: Batch = []

    for group in group_by_area(patches, limit):
        fits_alone = size_of(group) <= limit
        fits_current = size_of(current) + size_of(group) <= limit
        if current and fits_alone and not fits_current:
            batches.append(current)
            current = []

        for path, part in group:
            if current and size_of(current) + len(part) > limit:
                batches.append(current)
                current = []
            current.append((path, part))

    if current:
        batches.append(current)
    return batches
