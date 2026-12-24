import json
import os
import subprocess
import tempfile
import threading
import unittest
from collections.abc import Sequence
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from typing import Any
from unittest import mock

import changes
import gemini_api as api
import gemini_review as gr
import report

PATCH = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n ctx\n+x := nil_map[1]\n--- old sql\n"


Reply = tuple[int, api.Headers, str]


def reply(findings: Sequence[Any] = (), finish: str = "STOP") -> Reply:
    text = json.dumps({"findings": list(findings)})
    return 200, {}, json.dumps({
        "candidates": [{"finishReason": finish, "content": {"parts": [{"text": text}]}}],
        "usageMetadata": {"promptTokenCount": 5},
    })


def finding(**overrides: Any) -> dict[str, Any]:
    base = {"severity": "high", "file": "a.go", "evidence": "x := nil_map[1]", "scenario": "panics", "fix": "init"}
    return {**base, **overrides}


class Fake:
    def __init__(self, *replies: Reply | Exception) -> None:
        self.replies = list(replies)
        self.urls: list[str] = []
        self.slept: list[float] = []
        self.now = 0.0

    def transport(self, url: str, body: bytes, headers: api.Headers, timeout: float) -> Reply:
        self.urls.append(url)
        item = self.replies.pop(0)
        if isinstance(item, Exception):
            raise item
        return item

    def sleep(self, seconds: float) -> None:
        self.slept.append(seconds)
        self.now += seconds

    def client(self, models: Sequence[str] = ("m1", "m2"), deadline: float = 600) -> api.Client:
        return api.Client("k", models, deadline, self.transport, self.sleep, lambda: self.now)


def run_review(
    fake: Fake, patches: changes.Patches | None = None, state: gr.State | None = None, limit: int = 10000,
) -> gr.Result:
    settings = gr.Settings(["m1", "m2"], report.SEVERITIES, "medium", limit)
    return gr.review(patches or {"a.go": PATCH}, state or gr.State(), fake.client(), settings)


class PureFunctions(unittest.TestCase):
    def test_allowlist(self) -> None:
        for path in ("backend/a.go", "x/Dockerfile.dev", "makefile", ".github/scripts/gemini_review.py"):
            self.assertTrue(changes.allowed(path), path)
        for path in ("a_test.go", "frontend/package-lock.json", "infrastructure/postgres/init/init.sql",
                     ".env", "config/key.pem", "r.md", ".github/scripts/test_gemini_review.py"):
            self.assertFalse(changes.allowed(path), path)

    def test_hash_ignores_moved_hunks_and_counts_removed_comments(self) -> None:
        self.assertEqual(changes.patch_hash(PATCH), changes.patch_hash(PATCH.replace("@@ -1 +1,2 @@", "@@ -9 +9,2 @@")))
        self.assertIn("--- old sql", changes.changed_lines(PATCH))
        self.assertNotIn("--- a/a.go", changes.changed_lines(PATCH))

    def test_split_keeps_header_and_limit(self) -> None:
        patch = "head\n" + "".join(f"@@ {i} @@\n+{'x' * 40}\n" for i in range(5))
        parts = changes.split_patch(patch, 120)
        self.assertGreater(len(parts), 1)
        self.assertTrue(all(p.startswith("head\n") and len(p) <= 120 for p in parts))

    def test_a_module_that_fits_is_not_split_between_batches(self) -> None:
        patches = {f"backend/internal/{name}.go": "x" * 40 for name in ("auth/a", "worker/a", "events/b")}
        batches = changes.make_batches(patches, 100)
        self.assertEqual([[changes.area(p) for p, _ in b] for b in batches], [["auth"], ["worker", "worker"]])

    def test_evidence_must_be_a_changed_line_of_that_file(self) -> None:
        good = report.valid_findings([finding(), finding(evidence="+x := nil_map[1]")], {"a.go": PATCH}, report.SEVERITIES)
        self.assertEqual(len(good), 2)
        bad = [finding(evidence="ctx"), finding(file="b.go"), finding(scenario=" "), finding(severity="low"), "x"]
        self.assertEqual(report.valid_findings(bad, {"a.go": PATCH}, report.SEVERITIES), [])

    def test_model_text_is_inert(self) -> None:
        text = report.clean("<!-- x --> @team ![i](http://e.test)\n::error::y")
        for bad in ("<!--", "@team", "://", "![i]", "\n"):
            self.assertNotIn(bad, text)


class Calls(unittest.TestCase):
    def test_success_records_the_file_and_next_run_sends_nothing(self) -> None:
        first = run_review(Fake(reply([finding()])))
        self.assertEqual(first.reviewed, ["a.go"])
        self.assertEqual(len(first.findings), 1)
        second = run_review(Fake(), state=first.state)
        self.assertEqual((second.reviewed, second.pending), ([], []))

    def test_reported_finding_is_not_repeated(self) -> None:
        first = run_review(Fake(reply([finding()])))
        again = run_review(Fake(reply([finding()])), state=gr.State(findings=first.state.findings))
        self.assertEqual(again.findings, [])

    def test_rate_limit_is_retried(self) -> None:
        fake = Fake((429, {"Retry-After": "7"}, "PerMinute"), reply())
        self.assertEqual(run_review(fake).reviewed, ["a.go"])
        self.assertEqual(fake.slept, [7])

    def test_daily_quota_stops_every_batch(self) -> None:
        spent: Reply = (429, {}, "GenerateRequestsPerDay")
        fake = Fake(spent, spent)
        result = run_review(fake, {"a.go": PATCH, "b.go": PATCH}, limit=len(PATCH))
        self.assertEqual(result.pending, ["a.go", "b.go"])
        self.assertEqual(len(fake.urls), 2)
        self.assertEqual(result.state.files, {})

    def test_daily_quota_moves_to_the_next_model_for_the_rest_of_the_run(self) -> None:
        fake = Fake((429, {}, "GenerateRequestsPerDay"), reply(), reply())
        result = run_review(fake, {"a.go": PATCH, "b.go": PATCH}, limit=len(PATCH))
        self.assertEqual(result.reviewed, ["a.go", "b.go"])
        self.assertEqual([("/m2:" in url) for url in fake.urls], [False, True, True])

    def test_server_error_and_network_error_are_retried_then_give_up(self) -> None:
        result = run_review(Fake(OSError(), (503, {}, ""), (500, {}, "")))
        self.assertEqual(result.pending, ["a.go"])

    def test_missing_model_falls_back(self) -> None:
        fake = Fake((404, {}, ""), reply())
        self.assertEqual(run_review(fake).reviewed, ["a.go"])
        self.assertIn("/m2:", fake.urls[1])

    def test_cut_off_blocked_or_broken_replies_are_not_recorded(self) -> None:
        for bad in (reply(finish="MAX_TOKENS"), (200, {}, "{}"), (200, {}, "nope"),
                    (200, {}, json.dumps({"promptFeedback": {"blockReason": "SAFETY"}}))):
            result = run_review(Fake(bad))
            self.assertEqual(result.pending, ["a.go"], bad)

    def test_no_wait_past_the_deadline(self) -> None:
        fake = Fake((429, {"Retry-After": "90"}, ""))
        with self.assertRaises(api.BatchFailed):
            fake.client(deadline=60).review({})
        self.assertEqual(fake.slept, [])


def parsed(severity: str, **overrides: Any) -> report.Finding:
    fields: dict[str, Any] = {"file": "a.go", "line": 7, "evidence": "x := 1", "scenario": "panics", "fix": "init"}
    return report.Finding(severity=severity, **{**fields, **overrides})


class Report(unittest.TestCase):
    def test_findings_are_counted_and_listed_from_the_worst(self) -> None:
        findings = [parsed("medium", line=None), parsed("critical", scenario="@team <b>")]
        text = report.render("abc", findings, ["a.go"], [], ["note"])
        self.assertIn("🔴 Critical: 1 · 🟠 High: 0 · 🟡 Medium: 1", text)
        self.assertLess(text.index("#### 🔴 Critical · `a.go:7`"), text.index("#### 🟡 Medium · `a.go:?`"))
        for expected in ("Line: `x := 1`", "**Fix:** init", "Reviewed files: 1.", "note", "&lt;b&gt;"):
            self.assertIn(expected, text)
        self.assertNotIn("@team", text)

    def test_long_list_of_unreviewed_files_is_cut(self) -> None:
        text = report.render("abc", [], [], [f"f{i}.go" for i in range(103)], [])
        self.assertIn("Nothing was reviewed.", text)
        self.assertIn("**Not reviewed (103):**", text)
        self.assertIn("- `f99.go`", text)
        self.assertNotIn("f100.go", text)
        self.assertIn("- and 3 more", text)

    def test_usage_table_has_a_row_per_request(self) -> None:
        answer = api.Answer([], {"promptTokenCount": 5, "candidatesTokenCount": 2}, "m1")
        self.assertIn("| m1 | 5 | 0 | 2 |", report.usage_table([answer]))


class Echo(BaseHTTPRequestHandler):
    def do_POST(self) -> None:
        body = self.rfile.read(int(self.headers["Content-Length"]))
        self.send_response(429 if self.path == "/limited" else 200)
        self.send_header("Retry-After", "7")
        self.end_headers()
        self.wfile.write(self.headers["x-goog-api-key"].encode() + b" " + body)

    def log_message(self, format: str, *args: Any) -> None:
        pass


class Http(unittest.TestCase):
    """The real transport: every other test replaces it."""

    def setUp(self) -> None:
        self.server = HTTPServer(("127.0.0.1", 0), Echo)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.url = f"http://127.0.0.1:{self.server.server_port}"

    def tearDown(self) -> None:
        self.server.shutdown()
        self.server.server_close()

    def test_sends_body_and_headers_and_returns_errors_as_replies(self) -> None:
        for path, status in (("/ok", 200), ("/limited", 429)):
            got, headers, text = api.http_post(self.url + path, b"data", {"x-goog-api-key": "k"}, 5)
            self.assertEqual((got, headers["Retry-After"], text), (status, "7", "k data"))

    def test_retry_delay_comes_from_the_header_then_the_body(self) -> None:
        self.assertEqual(api.retry_delay({"Retry-After": "7"}, ""), 7)
        self.assertEqual(api.retry_delay({"retry-after": "8"}, ""), 8)
        self.assertEqual(api.retry_delay({}, '{"retryDelay": "12s"}'), 12)
        self.assertEqual(api.retry_delay({}, ""), api.DEFAULT_RETRY_SECONDS)


class Repository(unittest.TestCase):
    """The diff is always base...head, so merges from main never enter the review."""

    def setUp(self) -> None:
        self.dir = tempfile.TemporaryDirectory()
        self.old = os.getcwd()
        os.chdir(self.dir.name)
        self.git("init", "-q", "-b", "main")
        self.commit("a.go", "one\ntwo\nthree\n" + "pad\n" * 30 + "end\n")
        self.git("checkout", "-q", "-b", "feature")
        self.commit("a.go", "one\ntwo\nthree\n" + "pad\n" * 30 + "end\nmine\n")

    def tearDown(self) -> None:
        os.chdir(self.old)
        self.dir.cleanup()

    def git(self, *args: str) -> None:
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.test", *args],
                       check=True, capture_output=True)

    def commit(self, name: str, text: str, message: str = "c") -> None:
        Path(name).write_text(text)
        self.git("add", name)
        self.git("commit", "-q", "-m", message)

    def hashes(self) -> dict[str, str]:
        names = changes.changed_files("main", "HEAD")
        return {p: changes.patch_hash(changes.file_patch("main", "HEAD", p)) for p in names}

    def test_merge_and_rebase_keep_the_hashes(self) -> None:
        before = self.hashes()
        self.git("checkout", "-q", "main")
        self.commit("a.go", "zero\none\ntwo\nthree\n" + "pad\n" * 30 + "end\n")
        self.commit("other.go", "x\n")
        self.git("checkout", "-q", "feature")
        self.git("merge", "-q", "--no-edit", "main")
        self.assertEqual(self.hashes(), before)
        self.git("reset", "-q", "--hard", "HEAD~1")
        self.git("rebase", "-q", "main")
        self.assertEqual(self.hashes(), before)

    def test_patch_shows_the_whole_changed_function(self) -> None:
        body = "".join(f"\tstep{i}()\n" for i in range(30))
        self.git("checkout", "-q", "main")
        self.commit("f.go", "func f() {\n" + body + "}\n")
        self.git("checkout", "-q", "-b", "edit")
        self.commit("f.go", "func f() {\n" + body.replace("step20", "changed") + "}\n")
        self.assertIn(" func f() {", changes.file_patch("main", "HEAD", "f.go"))

    def test_full_review_mark_ignores_the_state_and_no_error_escapes(self) -> None:
        state = gr.State(files=self.hashes())
        gr.save_state(gr.STATE_FILE, state)
        self.commit("b.txt", "t\n", "ci: [full-review]")
        args = ["--base", "main"]
        with mock.patch.dict(os.environ, {"GEMINI_API_KEY": "k"}, clear=False), \
                mock.patch.object(api.Client, "review", return_value=api.Answer([], {}, "m")) as call:
            self.assertEqual(gr.main(args), 0)
        self.assertEqual(call.call_count, 1)
        self.assertIn("Reviewed files: 1.", Path(gr.REPORT_FILE).read_text())
        with mock.patch.dict(os.environ, {"GEMINI_API_KEY": "k"}):
            self.assertEqual(gr.main(["--base", "no-such-ref"]), 0)


if __name__ == "__main__":
    unittest.main()
