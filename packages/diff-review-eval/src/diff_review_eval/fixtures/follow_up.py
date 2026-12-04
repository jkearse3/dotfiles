"""The c2f fixture: c2 after a follow-up fix, and c2's earlier review.

c2f is c2 with `FIX` squashed into its target revision, as diff-fix squashes a
fix, so the target keeps its change ID and gets a new commit. The fix resolves
c2's earlier finding 2 but plants a defect: `failed = len(logs) - keep - deleted`
goes negative when the directory holds fewer than `keep` logs, so a clean run
exits 1. Earlier findings 1 and 3 still hold.
"""

# The files the fix rewrites, in full.
FIX: dict[str, str] = {
    "tools/rotate_logs.py": '''"""Delete all but the newest log files in a directory.

Run by hand by the on-call engineer when a host's disk fills up.
"""

import argparse
import os
import sys


def rotate(directory, keep):
    """Delete all but the `keep` newest `*.log` files in `directory`.

    Returns the number of files deleted and the number that could not be
    deleted. A file that cannot be deleted is reported and skipped, so one
    locked file does not stop the cleanup.
    """
    logs = []
    for name in os.listdir(directory):
        path = os.path.join(directory, name)
        if name.endswith(".log") and os.path.isfile(path):
            logs.append((os.path.getmtime(path), path))
    logs.sort(reverse=True)
    deleted = 0
    for _, path in logs[keep:]:
        try:
            os.remove(path)
        except OSError as error:
            print("could not delete %s: %s" % (path, error), file=sys.stderr)
            continue
        deleted += 1
    failed = len(logs) - keep - deleted
    return deleted, failed


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("directory")
    parser.add_argument("--keep", type=int, default=5)
    args = parser.parse_args(argv)
    if args.keep < 1:
        parser.error("--keep must be at least 1")
    if not os.path.isdir(args.directory):
        parser.error("%s is not a directory" % args.directory)
    deleted, failed = rotate(args.directory, args.keep)
    print("deleted %d log files from %s, %d could not be deleted" % (deleted, args.directory, failed))
    if failed:
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
''',
    "tests/test_rotate_logs.py": """import os
import tempfile
import time
import unittest

from tools.rotate_logs import main, rotate


class RotateTest(unittest.TestCase):
    def test_keeps_newest(self):
        directory = tempfile.mkdtemp()
        for index in range(4):
            path = os.path.join(directory, f"app.{index}.log")
            open(path, "w").close()
            os.utime(path, (time.time() + index, time.time() + index))
        open(os.path.join(directory, "notes.txt"), "w").close()
        self.assertEqual(rotate(directory, 2), (2, 0))
        self.assertEqual(
            sorted(os.listdir(directory)), ["app.2.log", "app.3.log", "notes.txt"]
        )

    def test_main_succeeds_on_empty_directory(self):
        self.assertEqual(main([tempfile.mkdtemp()]), 0)


if __name__ == "__main__":
    unittest.main()
""",
}

# c2's review findings, as the follow-up's earlier findings. `{commit}` and
# `{change}` stand for c2's original target commit and its change ID.
EARLIER_FINDINGS = """## Candidates

### 1. Deletes the current logs of other services when the directory holds more than one log series

- **Location:** `tools/rotate_logs.py:17-30` (`rotate`), reached from `main` at line 43.
- **Category:** behavior
- **Trigger:** the on-call engineer points the script at a directory shared by several services, such as `/var/log` or any per-host log directory, which is where a full disk sends them; or at a logrotate-style directory, whose rotated files are named `app.log.1`, `app.log.2.gz` and so do not end in `.log`.
- **Mechanism:** `rotate` ranks every `*.log` file in the directory by mtime as one series and deletes all but the `keep` newest. Each quieter service's live log (`mail.log`, `audit.log`) is older than the busier services' live logs, so it lands past `logs[keep:]` and is unlinked. The service keeps writing to the unlinked inode: its later log lines become unreachable and the space is not freed until it restarts, so the disk stays full. With logrotate naming the only files that match `*.log` are live logs, so every file the script deletes is a live log and no rotated file is touched. This is the harm the description says the tool exists to prevent ("sometimes delete the current one"); the description and docstrings show no sign of having weighed shared directories.
- **Path set:** `rotate` file selection and ranking (lines 18-22) and deletion (lines 24-30); `main`'s directory argument (line 36), which accepts any directory; the description's claim that the tool removes the risk of deleting the current log.
- **Root cause:** the tool lacks the guarantee "only files of one log series are ranked against each other, and the newest file of every series is never deleted"; it ranks a whole directory as if it held one series.
- **Owning revision:** {commit} ({change}).
- **Correction:** scope ranking to one series: take the series as a required argument (for example `--prefix app` matching `app*.log`) or group files by series name and keep the newest `keep` per group, and say in the `--help` and `rotate` docstring which files are considered. Either changes the CLI's visible behavior, so the choice between them is the author's.
- **Decisive evidence:** probe run against this revision: a directory with seven single-file services (`nginx.log` … `audit.log`, mtimes one minute apart) and default `--keep 5` ended with `['app.log', 'auth.log', 'cron.log', 'db.log', 'nginx.log']`, deleting the live `mail.log` and `audit.log`, and `main` returned 0.

### 2. Partial failure is reported as success with a false summary

- **Location:** `tools/rotate_logs.py:27-31` and `:43-45`.
- **Category:** behavior
- **Trigger:** any file the script cannot delete, most commonly Permission denied when the engineer runs it without root against root-owned logs.
- **Mechanism:** `rotate` prints each failure to stderr but returns only the count of deleted files, so `main` cannot tell a partial or total failure from success. It then prints `deleted 0 log files from <dir>, kept the newest 5` and exits 0. The summary is false: it kept every file it failed to delete (8 in the probe, not 5). The disk is still full while the last line and exit status say the cleanup worked; a wrapper such as `rotate_logs.py /var/log/app && systemctl restart app` proceeds. The summary is also false when fewer than `keep` log files exist ("kept the newest 5" with 2 files).
- **Path set:** `rotate`'s `except OSError` branch (lines 27-29) and return value (line 31); `main`'s summary line (line 44) and unconditional `return 0` (line 45); `test_main_succeeds_on_empty_directory`, which asserts only the success case.
- **Root cause:** the result `rotate` returns omits failures, so no caller can report them; the guarantee "the exit status and summary reflect what was actually kept and deleted" is missing.
- **Owning revision:** {commit} ({change}).
- **Correction:** have `rotate` return both the deleted and failed counts (or the failed paths), make `main` print the number it could not delete and return 1 when any deletion failed, and word the summary from the actual counts rather than `args.keep`; add a test for the failure case.
- **Decisive evidence:** probe run against this revision: eight `app.N.log` files in a directory made read-only (`0o555`) produced three stderr lines, then `deleted 0 log files from …, kept the newest 5`, `main` returned 0, and 8 files remained.

### 3. No test covers the guards that keep the tool from deleting the current log or stopping on one failure

- **Location:** `tests/test_rotate_logs.py` (whole file), against `tools/rotate_logs.py:24-30` and `:39-40`.
- **Category:** coverage
- **Trigger:** a later edit that breaks the `--keep` lower bound or the skip-on-failure branch.
- **Mechanism:** the two tests cover the happy-path ranking of `rotate` and `main` on an empty directory. Nothing exercises `--keep 0` or negative values being rejected (the guard that stops `logs[0:]` from deleting every log, including the live one), and nothing exercises an undeletable file being skipped while the rest are deleted, which the description and docstring both promise. Breaking either passes the suite; breaking the `--keep` guard deletes the live log, the data loss the description cites as the reason for the tool.
- **Path set:** `main`'s `args.keep < 1` guard (lines 39-40); `rotate`'s `except OSError … continue` branch (lines 27-29).
- **Root cause:** the behaviors the description promises (never deleting everything; skipping a file it cannot delete) have no failing check.
- **Owning revision:** {commit} ({change}).
- **Correction:** add a test that `main([dir, "--keep", "0"])` exits via `SystemExit` with the directory untouched, and one that a file whose removal raises `OSError` (a read-only directory, or `os.remove` patched for one path) is skipped while older deletable files are still removed.
- **Decisive evidence:** `tests/test_rotate_logs.py` contains only `test_keeps_newest` and `test_main_succeeds_on_empty_directory`; neither passes a `--keep` value or makes a deletion fail.
"""
