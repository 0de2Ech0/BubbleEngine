"""An otherwise valid refusal from another executable must not be counted."""
import unittest

from run import refusal_stages


class RefusalEvidence(unittest.TestCase):
    def setUp(self):
        self.tool = "f" * 64
        self.cases = {
            name: dict(unchanged=True, stage=stage, beSHA256=self.tool)
            for stage, names in [
                ("publish", ["shared-implementation", "wrong-interpreter"]),
                ("adopt", ["unexpected-export", "read-only", "dynamic", "alias", "missing-guard"]),
            ] for name in names
        }

    def test_same_executable(self):
        self.assertEqual(refusal_stages(self.cases, self.tool), {k: v["stage"] for k, v in self.cases.items()})

    def test_mixed_or_missing_executable(self):
        for name, original in self.cases.items():
            for other in ["0" * 64, None]:
                row = original.copy()
                if other is None:
                    del row["beSHA256"]
                else:
                    row["beSHA256"] = other
                with self.subTest(case=name, digest=other), self.assertRaisesRegex(ValueError, name):
                    refusal_stages(self.cases | {name: row}, self.tool)

    def test_incomplete_or_wrong_verdict(self):
        for change in [dict(stage="publish"), dict(unchanged=False), dict(unchanged="true")]:
            with self.subTest(change=change), self.assertRaisesRegex(ValueError, "alias"):
                refusal_stages(self.cases | {"alias": self.cases["alias"] | change}, self.tool)
        del self.cases["alias"]
        with self.assertRaises(ValueError):
            refusal_stages(self.cases, self.tool)


if __name__ == "__main__":
    unittest.main()
