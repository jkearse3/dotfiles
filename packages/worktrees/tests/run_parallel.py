"""Run a unittest suite in parallel, each test in its own Python process.

The worktrees tests spend most of their time waiting on jj, git, and shells, and
each builds its own temporary home and repository, so they can run side by
side. Run from the directory tests import from:

    python -m tests.run_parallel

Workers default to $NIX_BUILD_CORES, or the CPU count when it is unset or 0. The
run fails when any test fails, errors, or times out, when a test module cannot
be imported, or when discovery finds no tests. Each failing test's output is
printed as one block.
"""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import time
import unittest
from collections.abc import Iterator
from concurrent.futures import ThreadPoolExecutor, as_completed
from dataclasses import dataclass


def main() -> int:
    arguments = parse_arguments()

    loader = unittest.TestLoader()
    suite = loader.discover(
        arguments.start_directory, top_level_dir=arguments.top_level_directory
    )
    if len(loader.errors) > 0:
        for error in loader.errors:
            print(error, file=sys.stderr)
        print("error: test discovery failed", file=sys.stderr)
        return 1

    test_ids = list(iter_test_ids(suite))
    if len(test_ids) == 0:
        print(f"error: no tests found in {arguments.start_directory}", file=sys.stderr)
        return 1

    started = time.monotonic()
    failures: list[TestRun] = []
    with ThreadPoolExecutor(max_workers=worker_count()) as pool:
        runs = [
            pool.submit(
                run_test, test_id, arguments.top_level_directory, arguments.timeout
            )
            for test_id in test_ids
        ]
        for future in as_completed(runs):
            run = future.result()
            if run.failure is not None:
                failures.append(run)
                print(f"=== FAIL: {run.test_id} ({run.failure})\n{run.output}")

    elapsed = time.monotonic() - started
    print(f"Ran {len(test_ids)} tests in {elapsed:.1f}s: {len(failures)} failed")
    for run in sorted(failures, key=lambda run: run.test_id):
        print(f"  {run.test_id}")
    return 1 if len(failures) > 0 else 0


def parse_arguments() -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Run a unittest suite in parallel, one process per test."
    )
    _ = parser.add_argument(
        "--start-directory",
        default="tests",
        help="directory to discover test modules in (default: tests)",
    )
    _ = parser.add_argument(
        "--top-level-directory",
        default=".",
        help="directory test modules import from, where each test runs (default: .)",
    )
    _ = parser.add_argument(
        "--timeout",
        type=float,
        default=300,
        help="seconds before a test counts as hung and fails (default: 300)",
    )
    return parser.parse_args()


def iter_test_ids(suite: unittest.TestSuite) -> Iterator[str]:
    for test in suite:
        if isinstance(test, unittest.TestSuite):
            yield from iter_test_ids(test)
        else:
            yield test.id()


def worker_count() -> int:
    """Return $NIX_BUILD_CORES, or the CPU count when it is unset or 0."""
    cores = int(os.environ.get("NIX_BUILD_CORES", "0"))
    if cores > 0:
        return cores
    cpus = os.cpu_count()
    return cpus if cpus is not None else 1


@dataclass(frozen=True)
class TestRun:
    """One test's result and its combined stdout and stderr.

    FAILURE says how it failed, such as "failed" or "timed out after 300s", and
    is None when it passed.
    """

    test_id: str
    failure: str | None
    output: str


def run_test(test_id: str, directory: str, timeout: float) -> TestRun:
    """Run TEST_ID alone with `python -m unittest` from DIRECTORY."""
    try:
        completed = subprocess.run(
            [sys.executable, "-m", "unittest", test_id],
            cwd=directory,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            text=True,
            timeout=timeout,
            check=False,
        )
    except subprocess.TimeoutExpired as expired:
        output = expired.output
        if isinstance(output, bytes):
            output = output.decode(errors="replace")
        return TestRun(
            test_id=test_id,
            failure=f"timed out after {timeout:g}s",
            output=output or "",
        )

    return TestRun(
        test_id=test_id,
        failure=None if completed.returncode == 0 else "failed",
        output=completed.stdout,
    )


if __name__ == "__main__":
    sys.exit(main())
