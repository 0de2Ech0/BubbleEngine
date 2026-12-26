"""Evidence for one executable or language must not stand in for another."""
import os
import unittest
from pathlib import Path

from batch import STAGES, verify_rows, worker


class BatchEvidence(unittest.TestCase):
    def setUp(self):
        self.tool = "1" * 64
        self.rows = {k: dict(unchanged=True, stage=v, tool=self.tool, root="restricted" if k == "no-process"
                             else "original", receipt="2" * 64) for k, v in STAGES.items()}

    def verify(self):
        verify_rows(self.rows, self.tool, "original", "restricted")

    def test_complete(self):
        self.verify()

    def test_runtime_is_fixed_by_language(self):
        for language in ("python", "typescript", "rust"):
            fake = "other.exe" if os.name == "nt" else "other"
            for name in (fake, "../" + fake, str(Path(fake).resolve())):
                with self.subTest(language=language, name=name), self.assertRaisesRegex(ValueError, "worker name"):
                    worker(Path("."), language, "gate", Path("."), {"name": name})

    def test_mismatch(self):
        for field, value in [("root", "different"), ("stage", "projection"), ("tool", "3" * 64),
                             ("receipt", None), ("unchanged", 1)]:
            previous = dict(self.rows["alias"])
            self.rows["alias"][field] = value
            with self.subTest(field=field), self.assertRaisesRegex(ValueError, "alias"):
                self.verify()
            self.rows["alias"] = previous
        del self.rows["runtime"]
        with self.assertRaises(ValueError):
            self.verify()


if __name__ == "__main__":
    unittest.main()
