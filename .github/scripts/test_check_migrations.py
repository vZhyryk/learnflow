import os
import subprocess
import tempfile
import unittest
from pathlib import Path

import check_migrations as cm

OLD = "backend/migrations/000001_a.up.sql"
NEW = "backend/migrations/000002_b.up.sql"


class Migrations(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.TemporaryDirectory()
        self.old = os.getcwd()
        os.chdir(self.dir.name)
        self.git("init", "-q", "-b", "main")
        self.commit({OLD: "CREATE TABLE a (id int);\n"})
        self.git("checkout", "-q", "-b", "feature")

    def tearDown(self):
        os.chdir(self.old)
        self.dir.cleanup()

    def git(self, *args):
        subprocess.run(["git", "-c", "user.name=t", "-c", "user.email=t@example.test", *args],
                       check=True, capture_output=True)

    def commit(self, files):
        for name, text in files.items():
            Path(name).parent.mkdir(parents=True, exist_ok=True)
            Path(name).write_text(text)
        self.git("add", "-A")
        self.git("commit", "-q", "-m", "c")

    def test_whitespace_in_an_applied_migration_is_allowed(self):
        self.commit({OLD: "CREATE TABLE a (id    int);\n\n"})
        self.assertEqual(cm.check("main"), [])

    def test_edit_or_delete_of_an_applied_migration_fails(self):
        self.commit({OLD: "CREATE TABLE a (id bigint);\n"})
        self.assertEqual(len(cm.check("main")), 1)
        self.git("rm", "-q", OLD)
        self.git("commit", "-q", "-m", "d")
        self.assertEqual(len(cm.check("main")), 1)

    def test_new_migration_needs_all_mirrors(self):
        self.commit({NEW: "SELECT 1;\n"})
        self.assertEqual(len(cm.check("main")), 3)
        self.commit({m: "x\n" for m in cm.MIRRORS})
        self.assertEqual(cm.check("main"), [])

    def test_unknown_base_is_an_error(self):
        with self.assertRaises(subprocess.CalledProcessError):
            cm.check("no-such-ref")


if __name__ == "__main__":
    unittest.main()
