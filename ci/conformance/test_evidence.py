"""Check the entry inventory and the origin of recorded tariff results."""
import unittest

from run import refusal_stages
from tariff import CASES, observations


class EntryEvidence(unittest.TestCase):
    def setUp(self):
        self.rows = {"Rate": [
            dict(region=r, grams=g, cents=c, code=k,
                 calls=dict.fromkeys(("rate", "quote", "exchange"), int(k != "weight")))
            for r, g, c, k in CASES
        ]}

    def test_single_cannot_cover_dual(self):
        observations(["Rate"], self.rows)
        with self.assertRaisesRegex(ValueError, "entry mismatch"):
            observations(["Rate", "Express"], self.rows)

    def test_each_order_needs_its_own_outcome_and_counts(self):
        for i, edit in [(0, dict(cents=0)), (1, dict(grams=1)), (7, dict(region=0)),
                        (5, dict(calls={"rate": 1, "quote": 0, "exchange": 0}))]:
            rows = self.rows["Rate"].copy()
            rows[i] = rows[i] | edit
            with self.subTest(order=i), self.assertRaisesRegex(ValueError, "Rate"):
                observations(["Rate"], {"Rate": rows})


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
