"""Fixture sources by case ID.

`c2f` has no source of its own: it is `c2` with `follow_up.FIX` squashed into
its target.
"""

from diff_review_eval.fixtures.controls import SOURCES as CONTROL_SOURCES
from diff_review_eval.fixtures.planted_a import SOURCES as PLANTED_A_SOURCES
from diff_review_eval.fixtures.planted_b import SOURCES as PLANTED_B_SOURCES
from diff_review_eval.fixtures.source import FixtureSource

FIXTURE_SOURCES: dict[str, FixtureSource] = {
    **PLANTED_A_SOURCES,
    **PLANTED_B_SOURCES,
    **CONTROL_SOURCES,
}
