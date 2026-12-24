"""Advisory Gemini review of the files a branch changes. Never fails the build.

Steps: collect the diffs that were not reviewed yet (changes.py), send them in batches
(gemini_api.py), keep the well-founded findings and write the report (report.py).
"""

import argparse
import json
import os
import sys
from collections.abc import Sequence
from dataclasses import asdict, dataclass, field
from pathlib import Path

from changes import Batch, Patches, allowed, changed_files, file_patch, make_batches, patch_hash
from gemini_api import Answer, BatchFailed, Client, QuotaExhausted, build_body
from report import SEVERITIES, Finding, render, usage_table, valid_findings
from utils import git

FULL_REVIEW_MARK = "[full-review]"
# gemini-review.yml caches the state file and posts the report file.
STATE_FILE = ".gemini-state.json"
REPORT_FILE = "review.md"
RULES_DIR = Path(__file__).resolve().parent.parent / "review"
RULES_BY_SUFFIX = {".go": "go", ".sql": "sql", ".ts": "vue", ".vue": "vue"}


@dataclass(frozen=True)
class Settings:
    models: list[str]  # the first one is preferred
    severities: tuple[str, ...]
    thinking: str
    batch_limit: int  # characters of diff in one request


@dataclass
class State:
    """What earlier runs on this branch already did."""

    files: dict[str, str] = field(default_factory=dict)  # path -> hash of the reviewed changes
    findings: list[str] = field(default_factory=list)  # keys of the reported findings


@dataclass
class Result:
    findings: list[Finding] = field(default_factory=list)  # only new ones
    reviewed: list[str] = field(default_factory=list)
    pending: list[str] = field(default_factory=list)  # could not be reviewed
    answers: list[Answer] = field(default_factory=list)
    errors: list[str] = field(default_factory=list)
    discarded: int = 0  # findings that quoted no changed line
    state: State = field(default_factory=State)


def settings_for(mode: str) -> Settings:
    """Pull requests get the stronger model; pushes get the cheaper one and fewer severities."""
    env = os.environ.get
    if mode == "push":
        models = [env("GEMINI_PUSH_MODEL") or "gemini-3.5-flash-lite"]
        severities: tuple[str, ...] = SEVERITIES[:2]
    else:
        models = [env("GEMINI_MODEL") or "gemini-helium", "gemini-3.8-flash"]
        severities = SEVERITIES
    return Settings(
        models=models,
        severities=severities,
        thinking=env("GEMINI_THINKING") or "medium",
        batch_limit=int(env("GEMINI_MAX_BATCH_CHARS") or 150000),
    )


def load_state(path: str) -> State:
    """A missing or damaged file means nothing was reviewed yet."""
    try:
        saved = json.loads(Path(path).read_text())
        return State(files=dict(saved["files"]), findings=list(saved["findings"]))
    except (OSError, ValueError, KeyError, TypeError):
        return State()


def save_state(path: str, state: State) -> None:
    Path(path).write_text(json.dumps(asdict(state)))


def rules_for(paths: set[str]) -> str:
    """The common rules plus the rules of every file type in the batch."""
    names = {RULES_BY_SUFFIX.get(Path(path).suffix) for path in paths}
    files = [RULES_DIR / "common.md"]
    files += [RULES_DIR / f"{name}.md" for name in sorted(n for n in names if n)]
    return "\n\n".join(file.read_text() for file in files if file.exists())


def paths_of(batch: Batch) -> set[str]:
    return {path for path, _ in batch}


def review(patches: Patches, state: State, client: Client, settings: Settings) -> Result:
    """Reviews the files whose changes are not in the state yet."""
    todo = {path: patch for path, patch in patches.items() if state.files.get(path) != patch_hash(patch)}
    batches = make_batches(todo, settings.batch_limit)

    result = Result()
    failed: set[str] = set()
    found: list[Finding] = []

    for number, batch in enumerate(batches):
        paths = paths_of(batch)
        diff = "".join(part for _, part in batch)
        body = build_body(diff, rules_for(paths), settings.severities, settings.thinking)
        try:
            answer = client.review(body)
        except BatchFailed as err:
            result.errors.append(str(err))
            failed |= paths
            continue
        except QuotaExhausted as err:
            result.errors.append(str(err))
            for unsent in batches[number:]:
                failed |= paths_of(unsent)
            break

        result.answers.append(answer)
        batch_patches = {path: patches[path] for path in paths}
        kept = valid_findings(answer.findings, batch_patches, settings.severities)
        result.discarded += len(answer.findings) - len(kept)
        found += kept

    reported = set(state.findings)
    for finding in found:
        if finding.key not in reported:
            reported.add(finding.key)
            result.findings.append(finding)

    result.reviewed = sorted(set(todo) - failed)
    result.pending = sorted(failed)

    # Keep the hashes of files still in the diff and add the ones reviewed now.
    files = {path: digest for path, digest in state.files.items() if path in patches}
    for path in result.reviewed:
        files[path] = patch_hash(patches[path])
    result.state = State(files=files, findings=sorted(reported))

    return result


def report_notes(result: Result, skipped: int) -> list[str]:
    models = ", ".join(sorted({answer.model for answer in result.answers})) or "none"
    return [
        f"Files outside the review filter: {skipped}.",
        f"Model requests answered: {len(result.answers)} ({models}).",
        f"Findings discarded (quoted line not found among the changes): {result.discarded}.",
    ]


def publish(report: str, answers: Sequence[Answer]) -> None:
    """Writes the report for the PR comment and adds it, with token usage, to the run summary."""
    Path(REPORT_FILE).write_text(report)
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a") as handle:
            handle.write(report + "\n" + usage_table(answers))


def run(args: argparse.Namespace) -> int:
    key = os.environ.get("GEMINI_API_KEY")
    if not key:
        print("::notice::GEMINI_API_KEY is not set, review skipped")
        return 0

    names = changed_files(args.base, args.head)
    patches = {path: file_patch(args.base, args.head, path) for path in names if allowed(path)}

    last_commit_message = git("log", "-1", "--format=%B", args.head)
    if FULL_REVIEW_MARK in last_commit_message:
        state = State()
    else:
        state = load_state(STATE_FILE)

    settings = settings_for(args.mode)
    deadline = int(os.environ.get("GEMINI_DEADLINE_SECONDS") or 600)
    client = Client(key, settings.models, deadline)

    result = review(patches, state, client, settings)
    save_state(STATE_FILE, result.state)

    if not result.reviewed and not result.pending:
        print("::notice::no new changes to review")
        return 0

    for error in sorted(set(result.errors)):
        print(f"::warning::Gemini review incomplete: {error}")

    head = git("rev-parse", "--short", args.head).strip()
    skipped = sum(not allowed(name) for name in names)
    report = render(head, result.findings, result.reviewed, result.pending, report_notes(result, skipped))
    publish(report, result.answers)
    return 0


def parse_args(argv: Sequence[str] | None) -> argparse.Namespace:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=("pr", "push"), default="pr")
    parser.add_argument("--base", default="origin/main")
    parser.add_argument("--head", default="HEAD")
    return parser.parse_args(argv)


def main(argv: Sequence[str] | None = None) -> int:
    args = parse_args(argv)
    try:
        return run(args)
    except Exception as err:  # advisory: an unexpected error must not fail the build
        print(f"::warning::Gemini review failed: {type(err).__name__}")
        return 0


if __name__ == "__main__":
    sys.exit(main())
