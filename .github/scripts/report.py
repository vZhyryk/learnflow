"""What to do with the model's answer: drop unfounded findings and write the Markdown report."""

import hashlib
from collections.abc import Sequence
from dataclasses import dataclass
from typing import Any

from changes import Patches, changed_lines
from gemini_api import Answer

SEVERITIES = ("critical", "high", "medium")  # from the worst
BADGES = {"critical": "🔴 Critical", "high": "🟠 High", "medium": "🟡 Medium"}

MAX_REPORT_CHARS = 60000  # GitHub limits the size of a comment
MAX_LISTED_FILES = 100


@dataclass(frozen=True)
class Finding:
    severity: str
    file: str
    line: int | None
    evidence: str  # the changed line the model quotes
    scenario: str
    fix: str

    @property
    def key(self) -> str:
        """Identifies the finding between runs, so it is reported once."""
        return hashlib.sha256(f"{self.file}\0{self.evidence}".encode()).hexdigest()[:24]


def parse_finding(item: Any, patches: Patches, severities: Sequence[str]) -> Finding | None:
    """Returns None unless the finding quotes a changed line of the file it names."""
    if not isinstance(item, dict) or item.get("severity") not in severities:
        return None

    path = item.get("file")
    if not isinstance(path, str) or path not in patches:
        return None

    evidence = str(item.get("evidence", "")).strip()
    if evidence.startswith(("+", "-")):
        evidence = evidence[1:].strip()
    if len(evidence) < 3:
        return None

    scenario = str(item.get("scenario", ""))
    if not scenario.strip():
        return None

    quoted_line_exists = any(evidence in line[1:] for line in changed_lines(patches[path]))
    if not quoted_line_exists:
        return None

    line = item.get("line")
    return Finding(
        severity=item["severity"],
        file=path,
        line=line if isinstance(line, int) else None,
        evidence=evidence,
        scenario=scenario,
        fix=str(item.get("fix", "")),
    )


def valid_findings(items: Sequence[Any], patches: Patches, severities: Sequence[str]) -> list[Finding]:
    parsed = [parse_finding(item, patches, severities) for item in items]
    return [finding for finding in parsed if finding is not None]


def clean(value: object, limit: int = 600) -> str:
    """Makes model text inert in GitHub Markdown: no HTML, links or mentions."""
    text = " ".join(str(value).split())[:limit]
    text = text.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    text = text.replace("@", "@\u200b").replace("://", ":\u200b//")
    return text.replace("[", "\\[").replace("]", "\\]")


def inline_code(value: str) -> str:
    """Wraps text in backticks, removing the ones inside so it cannot break out."""
    return "`" + value.replace("`", "") + "`"


def count_line(findings: Sequence[Finding]) -> str:
    counts = []
    for severity, badge in BADGES.items():
        number = sum(finding.severity == severity for finding in findings)
        counts.append(f"{badge}: {number}")
    return " · ".join(counts)


def finding_block(finding: Finding) -> list[str]:
    line = "?" if finding.line is None else finding.line
    location = inline_code(f"{finding.file}:{line}")
    quoted = " ".join(finding.evidence.split())[:200]
    return [
        f"#### {BADGES[finding.severity]} · {location}",
        clean(finding.scenario),
        "",
        f"Line: {inline_code(quoted)}",
        "",
        f"**Fix:** {clean(finding.fix)}",
        "",
    ]


def pending_block(pending: Sequence[str]) -> list[str]:
    block = [f"**Not reviewed ({len(pending)}):**"]
    block += [f"- {inline_code(path)}" for path in pending[:MAX_LISTED_FILES]]
    hidden = len(pending) - MAX_LISTED_FILES
    if hidden > 0:
        block.append(f"- and {hidden} more")
    return block


def render(
    head: str,
    findings: Sequence[Finding],
    reviewed: Sequence[str],
    pending: Sequence[str],
    notes: Sequence[str],
) -> str:
    lines = [f"### Gemini review (advisory, `{head}`)", ""]

    if findings:
        worst_first = sorted(findings, key=lambda finding: SEVERITIES.index(finding.severity))
        lines += [count_line(findings), ""]
        for finding in worst_first:
            lines += finding_block(finding)
    elif reviewed:
        lines.append("No new findings.")
    else:
        lines.append("Nothing was reviewed.")

    lines += ["", f"Reviewed files: {len(reviewed)}."]
    if pending:
        lines += pending_block(pending)
    for note in notes:
        lines += ["", note]

    return "\n".join(lines)[:MAX_REPORT_CHARS] + "\n"


def usage_table(answers: Sequence[Answer]) -> str:
    rows = ["| model | input | thinking | output |", "|---|---|---|---|"]
    for answer in answers:
        usage = answer.usage
        rows.append(
            f"| {clean(answer.model, 60)} "
            f"| {usage.get('promptTokenCount', 0)} "
            f"| {usage.get('thoughtsTokenCount', 0)} "
            f"| {usage.get('candidatesTokenCount', 0)} |"
        )
    return "\n".join(rows) + "\n"
