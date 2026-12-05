"""The diff-review-eval command line: parse arguments and run one command."""

from __future__ import annotations

import argparse
import os
import sys
from collections.abc import Sequence
from pathlib import Path

from diff_review_eval.cases import TIERS, CaseDataError
from diff_review_eval.commands.init import (
    MAX_VARIANTS,
    InitUsageError,
    init_run,
    parse_variant,
)
from diff_review_eval.commands.judge import (
    FAILED_MARKER,
    MissingResultsError,
    judge_run,
)
from diff_review_eval.commands.score import JudgmentError, score_run
from diff_review_eval.fixture_repos import FixtureBuildError
from diff_review_eval.pr_repos import GITHUB_URL_VARIABLE, FetchError, default_cache
from diff_review_eval.run import RunError

PROGRAM = "diff-review-eval"
# The exit status argparse uses for a command line it cannot act on.
USAGE_ERROR = 2
# The package's flake revision, which the Nix wrapper sets.
REVISION_VARIABLE = "DIFF_REVIEW_EVAL_REVISION"


def main(argv: Sequence[str] | None = None) -> int:
    """Run the command ARGV names; return the exit status.

    0 means success, 1 a failure the message explains, and 2 an argument the
    command cannot act on.
    """
    parser, command_parsers = _parser()
    arguments = parser.parse_args(argv)
    try:
        match arguments.command:
            case "init":
                variants = [parse_variant(value) for value in arguments.variants]
                _ = init_run(
                    Path(arguments.run_dir),
                    arguments.tier,
                    variants,
                    Path(arguments.cache) if arguments.cache else default_cache(),
                    os.environ.get(REVISION_VARIABLE, "unknown"),
                    arguments.case_ids or (),
                )
            case "judge":
                _ = judge_run(Path(arguments.run_dir))
            case "score":
                print(score_run(Path(arguments.run_dir)), end="")
            case _:
                raise AssertionError(f"unhandled command {arguments.command}")
    except InitUsageError as error:
        command_parsers[arguments.command].error(str(error))
    except (
        CaseDataError,
        FetchError,
        FixtureBuildError,
        JudgmentError,
        MissingResultsError,
        RunError,
    ) as error:
        print(f"{PROGRAM}: {error}", file=sys.stderr)
        return 1
    return 0


def completion_parser() -> argparse.ArgumentParser:
    """Return the parser main uses, with each argument's completion sources.

    argparse-completions calls this at build time; diff-review-eval never
    imports argparse_completions when it runs.
    """
    from argparse_completions import Directories, argument, complete_with

    parser, _ = _parser()
    for command in ("init", "judge", "score"):
        complete_with(argument(parser, command, "run_dir"), Directories())
    complete_with(argument(parser, "init", "--cache"), Directories())
    return parser


def _parser() -> tuple[argparse.ArgumentParser, dict[str, argparse.ArgumentParser]]:
    """Return the command-line parser and each command's own parser, by name."""
    parser = argparse.ArgumentParser(
        prog=PROGRAM,
        description=(
            "Compare versions of the diff-review skill's reviewer on fixed cases: "
            + "init prepares a run and its reviewer briefs, judge writes the judge "
            + "briefs once every review is done, and score prints the totals. "
            + "Reviewers and judges are fresh agents the caller dispatches; this "
            + "command starts none."
        ),
    )
    commands = parser.add_subparsers(dest="command", required=True)

    init = commands.add_parser(
        "init",
        help="prepare a run: copy each variant, set up every case for it, and "
        + "write the reviewer briefs",
        description=(
            "Prepare RUN_DIR: copy each variant's skill directory, build each "
            + "fixture case and fetch each PR case of the tier, or only those "
            + "--case names, give every variant its own copy of every case, and "
            + "write one reviewer brief per variant and case, listed in "
            + "RUN_DIR/run.json. PR commits are fetched over HTTPS from "
            + "github.com, or from "
            + f"${GITHUB_URL_VARIABLE} when set, without the user's Git "
            + "configuration."
        ),
    )
    _ = init.add_argument(
        "run_dir",
        metavar="RUN_DIR",
        help="the run directory to create; it must not exist or lie inside a Git "
        + "or jj working copy",
    )
    _ = init.add_argument(
        "--tier",
        required=True,
        choices=TIERS,
        help="quick (8 cases) or full (23 cases)",
    )
    _ = init.add_argument(
        "--variant",
        action="append",
        dest="variants",
        required=True,
        metavar="NAME=SKILL_DIR",
        help="a diff-review skill directory to evaluate under NAME (lowercase "
        + f"letters, digits, and hyphens); repeat for 1 to {MAX_VARIANTS} variants",
    )
    _ = init.add_argument(
        "--case",
        action="append",
        dest="case_ids",
        metavar="ID",
        help="limit the run to this case of the tier; repeat for several",
    )
    _ = init.add_argument(
        "--cache",
        metavar="DIR",
        help="the PR clone cache shared across runs (default: "
        + "$XDG_CACHE_HOME/diff-review-eval, or ~/.cache/diff-review-eval when "
        + "XDG_CACHE_HOME is unset or relative)",
    )

    judge = commands.add_parser(
        "judge",
        help="once every review has its result, record changed repositories and "
        + "write the judge briefs",
        description=(
            "Once every reviewer brief in RUN_DIR/run.json has its result, record "
            + "in RUN_DIR/changed.json each case repository a review changed, and "
            + "write one judge brief per PR case and per group of up to four "
            + "fixture cases, listed in RUN_DIR/judging/judges.json. A result "
            + f"whose first line is {FAILED_MARKER} counts as a failed review. "
            + "Exits 1, listing them, while any result is missing."
        ),
    )
    _ = judge.add_argument(
        "run_dir", metavar="RUN_DIR", help="a run directory init prepared"
    )

    score = commands.add_parser(
        "score",
        help="validate the judgments and print the run's totals as Markdown",
        description=(
            "Validate every judgment in RUN_DIR/judgments and print each "
            + "variant's totals, the known bugs found per case, and warnings for "
            + "changed repositories and failed reviews, as Markdown. Exits 1, "
            + "naming the file and problem, while a judgment is missing or "
            + "malformed."
        ),
    )
    _ = score.add_argument(
        "run_dir", metavar="RUN_DIR", help="a run directory judge prepared"
    )

    return parser, {"init": init, "judge": judge, "score": score}
