import io
import os
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path

import check_migrations as cm

OLD = "backend/migrations/000001_a.up.sql"
NEW = "backend/migrations/000002_b.up.sql"


class Migrations(unittest.TestCase):
    def setUp(self) -> None:
        self.dir = tempfile.TemporaryDirectory()
        self.old = os.getcwd()
        os.chdir(self.dir.name)
        self.git("init", "-q", "-b", "main")
        self.commit({OLD: "CREATE TABLE a (id int);\n"})
        self.git("checkout", "-q", "-b", "feature")

    def tearDown(self) -> None:
        os.chdir(self.old)
        self.dir.cleanup()

    def git(self, *args: str) -> None:
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.test", *args],
                       check=True, capture_output=True)

    def commit(self, files: dict[str, str]) -> None:
        for name, text in files.items():
            Path(name).parent.mkdir(parents=True, exist_ok=True)
            Path(name).write_text(text)
        self.git("add", "-A")
        self.git("commit", "-q", "-m", "c")

    def test_whitespace_in_an_applied_migration_is_allowed(self) -> None:
        self.commit({OLD: "CREATE TABLE a (id    int);\n\n"})
        self.assertEqual(cm.check("main"), [])

    def test_edit_or_delete_of_an_applied_migration_fails(self) -> None:
        self.commit({OLD: "CREATE TABLE a (id bigint);\n"})
        self.assertEqual(len(cm.check("main")), 1)
        self.git("rm", "-q", OLD)
        self.git("commit", "-q", "-m", "d")
        self.assertEqual(len(cm.check("main")), 1)

    def test_new_migration_needs_all_mirrors(self) -> None:
        self.commit({NEW: "SELECT 1;\n"})
        self.assertEqual(len(cm.check("main")), 3)
        self.commit({m: "x\n" for m in cm.MIRRORS})
        self.assertEqual(cm.check("main"), [])

    def run_main(self) -> tuple[int, str]:
        with redirect_stdout(io.StringIO()) as out:
            code = cm.main(["--base", "main"])
        return code, out.getvalue()

    def test_exit_code_fails_the_build_only_on_a_problem(self) -> None:
        self.assertEqual(self.run_main(), (0, ""))
        self.commit({OLD: "CREATE TABLE a (id bigint);\n"})
        self.assertEqual(self.run_main(), (1, f"::error::applied migration changed: {OLD}\n"))

    def test_unknown_base_is_an_error(self) -> None:
        with self.assertRaises(subprocess.CalledProcessError):
            cm.check("no-such-ref")


if __name__ == "__main__":
    unittest.main()
