"""The case catalog: its contents and the parser's refusals."""

import unittest
from typing import override

from diff_review_eval.cases import (
    SEVERE,
    CaseDataError,
    PrCase,
    load_catalog,
    parse_catalog,
)

from tests.support import SourceProject, small_catalog


class CatalogTest(unittest.TestCase):
    def test_tiers_and_benchmark_known_bugs(self) -> None:
        catalog = load_catalog()
        self.assertEqual(len(catalog.for_tier("quick")), 8)
        self.assertEqual(len(catalog.for_tier("full")), 23)
        pr_bugs = [
            bug
            for case in catalog.cases
            if isinstance(case, PrCase)
            for bug in case.known_bugs
        ]
        self.assertEqual(len(pr_bugs), 45)
        self.assertEqual(len([bug for bug in pr_bugs if bug.severity in SEVERE]), 25)
        held = [bug for bug in pr_bugs if bug.disputed is None]
        self.assertEqual(len(held), 25)
        self.assertEqual(len([bug for bug in held if bug.severity in SEVERE]), 20)

    def test_quick_tier_cases(self) -> None:
        self.assertEqual(
            [case.id for case in load_catalog().for_tier("quick")],
            [
                "f01",
                "c1",
                "c2",
                "c3",
                "sentry-greptile-5",
                "cal.com-10967",
                "keycloak-36880",
                "discourse-graphite-4",
            ],
        )


class ParserTest(unittest.TestCase):
    @override
    def setUp(self) -> None:
        catalog = small_catalog(SourceProject("a", "b", "c", "d"))
        self.document = {
            "benchmark": {
                "repository": catalog.benchmark.repository,
                "commit": catalog.benchmark.commit,
                "files": catalog.benchmark.files,
                "license": catalog.benchmark.license_file,
            },
            "cases": [
                {
                    "id": "f01",
                    "kind": "fixture",
                    "tiers": ["quick"],
                    "known_bugs": [
                        {"id": "G1", "severity": "High", "description": "bug"}
                    ],
                    "bait": [],
                }
            ],
        }

    def test_accepts_a_valid_catalog(self) -> None:
        self.assertEqual(
            [case.id for case in parse_catalog(self.document).cases], ["f01"]
        )

    def test_rejects_a_duplicate_case_id(self) -> None:
        self.document["cases"].append(dict(self.document["cases"][0]))
        with self.assertRaisesRegex(CaseDataError, "case f01: duplicate case ID"):
            _ = parse_catalog(self.document)

    def test_rejects_an_unknown_severity(self) -> None:
        self.document["cases"][0]["known_bugs"][0]["severity"] = "Huge"
        with self.assertRaisesRegex(
            CaseDataError, r"case f01: known_bugs\[0\]: unknown severity 'Huge'"
        ):
            _ = parse_catalog(self.document)

    def test_rejects_an_empty_dispute(self) -> None:
        self.document["cases"][0]["known_bugs"][0]["disputed"] = " "
        with self.assertRaisesRegex(
            CaseDataError, r"case f01: known_bugs\[0\]: disputed: empty"
        ):
            _ = parse_catalog(self.document)

    def test_rejects_an_unknown_tier(self) -> None:
        self.document["cases"][0]["tiers"] = ["slow"]
        with self.assertRaisesRegex(
            CaseDataError, "case f01: tiers: unknown tier 'slow'"
        ):
            _ = parse_catalog(self.document)

    def test_rejects_a_missing_field(self) -> None:
        del self.document["cases"][0]["bait"]
        with self.assertRaisesRegex(CaseDataError, "case f01: missing field bait"):
            _ = parse_catalog(self.document)


if __name__ == "__main__":
    _ = unittest.main()
