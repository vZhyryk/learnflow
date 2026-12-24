import json
import os
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import gemini_review as gr

PATCH = "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1,2 @@\n ctx\n+x := nil_map[1]\n--- old sql\n"


def reply(findings=(), finish="STOP"):
    text = json.dumps({"findings": list(findings)})
    return 200, {}, json.dumps({
        "candidates": [{"finishReason": finish, "content": {"parts": [{"text": text}]}}],
        "usageMetadata": {"promptTokenCount": 5},
    })


def finding(**changes):
    base = {"severity": "high", "file": "a.go", "evidence": "x := nil_map[1]", "scenario": "panics", "fix": "init"}
    return {**base, **changes}


class Fake:
    def __init__(self, *replies):
        self.replies, self.urls, self.slept, self.now = list(replies), [], [], 0

    def transport(self, url, body, headers, timeout):
        self.urls.append(url)
        item = self.replies.pop(0)
        if isinstance(item, Exception):
            raise item
        return item

    def sleep(self, seconds):
        self.slept.append(seconds)
        self.now += seconds

    def client(self, models=("m1", "m2"), deadline=600):
        return gr.Client("k", models, deadline, self.transport, self.sleep, lambda: self.now)


def run_review(fake, patches=None, state=None, limit=10000):
    return gr.review(patches or {"a.go": PATCH}, state or {"files": {}, "findings": []},
                     fake.client(), "/nonexistent", gr.SEVERITIES, "medium", limit)


class PureFunctions(unittest.TestCase):
    def test_allowlist(self):
        for path in ("backend/a.go", "x/Dockerfile.dev", "makefile", ".github/scripts/gemini_review.py"):
            self.assertTrue(gr.allowed(path), path)
        for path in ("a_test.go", "frontend/package-lock.json", "infrastructure/postgres/init/init.sql",
                     ".env", "config/key.pem", "r.md", ".github/scripts/test_gemini_review.py"):
            self.assertFalse(gr.allowed(path), path)

    def test_hash_ignores_moved_hunks_and_counts_removed_comments(self):
        self.assertEqual(gr.patch_hash(PATCH), gr.patch_hash(PATCH.replace("@@ -1 +1,2 @@", "@@ -9 +9,2 @@")))
        self.assertIn("--- old sql", gr.changed_lines(PATCH))
        self.assertNotIn("--- a/a.go", gr.changed_lines(PATCH))

    def test_split_keeps_header_and_limit(self):
        patch = "head\n" + "".join(f"@@ {i} @@\n+{'x' * 40}\n" for i in range(5))
        parts = gr.split_patch(patch, 120)
        self.assertGreater(len(parts), 1)
        self.assertTrue(all(p.startswith("head\n") and len(p) <= 120 for p in parts))

    def test_evidence_must_be_a_changed_line_of_that_file(self):
        good = gr.valid_findings([finding(), finding(evidence="+x := nil_map[1]")], {"a.go": PATCH}, gr.SEVERITIES)
        self.assertEqual(len(good), 2)
        bad = [finding(evidence="ctx"), finding(file="b.go"), finding(scenario=" "), finding(severity="low"), "x"]
        self.assertEqual(gr.valid_findings(bad, {"a.go": PATCH}, gr.SEVERITIES), [])

    def test_model_text_is_inert(self):
        text = gr.clean("<!-- x --> @team ![i](http://e.test)\n::error::y")
        for bad in ("<!--", "@team", "://", "![i]", "\n"):
            self.assertNotIn(bad, text)


class Calls(unittest.TestCase):
    def test_success_records_the_file_and_next_run_sends_nothing(self):
        first = run_review(Fake(reply([finding()])))
        self.assertEqual(first["reviewed"], ["a.go"])
        self.assertEqual(len(first["findings"]), 1)
        second = run_review(Fake(), state=first["state"])
        self.assertEqual((second["reviewed"], second["pending"]), ([], []))

    def test_reported_finding_is_not_repeated(self):
        first = run_review(Fake(reply([finding()])))
        again = run_review(Fake(reply([finding()])), state={"files": {}, "findings": first["state"]["findings"]})
        self.assertEqual(again["findings"], [])

    def test_rate_limit_is_retried(self):
        fake = Fake((429, {"Retry-After": "7"}, "PerMinute"), reply())
        self.assertEqual(run_review(fake)["reviewed"], ["a.go"])
        self.assertEqual(fake.slept, [7])

    def test_daily_quota_stops_every_batch(self):
        fake = Fake((429, {}, "GenerateRequestsPerDay"))
        result = run_review(fake, {"a.go": PATCH, "b.go": PATCH}, limit=len(PATCH))
        self.assertEqual(result["pending"], ["a.go", "b.go"])
        self.assertEqual(len(fake.urls), 1)
        self.assertEqual(result["state"]["files"], {})

    def test_server_error_and_network_error_are_retried_then_give_up(self):
        result = run_review(Fake(OSError(), (503, {}, ""), (500, {}, "")))
        self.assertEqual(result["pending"], ["a.go"])

    def test_missing_model_falls_back(self):
        fake = Fake((404, {}, ""), reply())
        self.assertEqual(run_review(fake)["reviewed"], ["a.go"])
        self.assertIn("/m2:", fake.urls[1])

    def test_cut_off_blocked_or_broken_replies_are_not_recorded(self):
        for bad in (reply(finish="MAX_TOKENS"), (200, {}, "{}"), (200, {}, "nope"),
                    (200, {}, json.dumps({"promptFeedback": {"blockReason": "SAFETY"}}))):
            result = run_review(Fake(bad))
            self.assertEqual(result["pending"], ["a.go"], bad)

    def test_no_wait_past_the_deadline(self):
        fake = Fake((429, {"Retry-After": "90"}, ""))
        with self.assertRaises(gr.BatchFailed):
            fake.client(deadline=60).review({})
        self.assertEqual(fake.slept, [])


class Repository(unittest.TestCase):
    """The diff is always base...head, so merges from main never enter the review."""

    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.old = os.getcwd()
        os.chdir(self.dir.name)
        self.git("init", "-q", "-b", "main")
        self.commit("a.go", "one\ntwo\nthree\n" + "pad\n" * 30 + "end\n")
        self.git("checkout", "-q", "-b", "feature")
        self.commit("a.go", "one\ntwo\nthree\n" + "pad\n" * 30 + "end\nmine\n")

    def tearDown(self):
        os.chdir(self.old)
        self.dir.cleanup()

    def git(self, *args):
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.test", *args],
                       check=True, capture_output=True)

    def commit(self, name, text, message="c"):
        Path(name).write_text(text)
        self.git("add", name)
        self.git("commit", "-q", "-m", message)

    def hashes(self):
        names = gr.changed_files("main", "HEAD")
        return {p: gr.patch_hash(gr.file_patch("main", "HEAD", p)) for p in names}

    def test_merge_and_rebase_keep_the_hashes(self):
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

    def test_full_review_mark_ignores_the_state_and_no_error_escapes(self):
        state = {"files": self.hashes(), "findings": []}
        Path("s.json").write_text(json.dumps(state))
        self.commit("b.txt", "t\n", "ci: [full-review]")
        args = ["--base", "main", "--state", "s.json", "--out", "r.md", "--rules", "none"]
        with mock.patch.dict(os.environ, {"GEMINI_API_KEY": "k"}, clear=False), \
                mock.patch.object(gr.Client, "review", return_value=([], {}, "m")) as call:
            self.assertEqual(gr.main(args), 0)
        self.assertEqual(call.call_count, 1)
        self.assertIn("Reviewed files: 1.", Path("r.md").read_text())
        with mock.patch.dict(os.environ, {"GEMINI_API_KEY": "k"}):
            self.assertEqual(gr.main(["--base", "no-such-ref"]), 0)


if __name__ == "__main__":
    unittest.main()
