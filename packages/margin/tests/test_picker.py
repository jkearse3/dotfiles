"""Picking documents to close in fzf when margin close is given none."""

from __future__ import annotations

import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from typing import final, override

from .support import Margin

# A fake fzf printing the choices that contain a word of $FAKE_FZF_PICK, as if
# each were marked with Tab, or exiting 1 as fzf does when nothing matches.
FAKE_FZF = f"""\
#!{sys.executable}
import os, sys

assert "--multi" in sys.argv and "--header-lines=1" in sys.argv
words = os.environ["FAKE_FZF_PICK"].split()
picked = [line for line in sys.stdin.readlines()[1:] if any(w in line for w in words)]
sys.stdout.writelines(picked)
sys.exit(0 if picked else 1)
"""

# Runs its arguments with the terminal open as descriptor argv[1] as /dev/tty.
WITH_TERMINAL = """\
import fcntl, os, sys, termios
fcntl.ioctl(int(sys.argv[1]), termios.TIOCSCTTY, 0)
os.execvp(sys.argv[2], sys.argv[2:])
"""


@final
class PickerTests(unittest.TestCase):
    @override
    def setUp(self) -> None:
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        fzf = self.root / "fzf"
        _ = fzf.write_text(FAKE_FZF)
        fzf.chmod(0o755)
        self.margin = Margin({"MARGIN_FZF_PATH": str(fzf)})
        self.addCleanup(self.margin.stop)

    def serve(self, *titles: str) -> None:
        for title in titles:
            document = self.root / f"{title}.md"
            _ = document.write_text(f"# {title}")
            _ = self.margin.run("serve", str(document))

    def close_picking(
        self, words: str, *, terminal: bool = True
    ) -> subprocess.CompletedProcess[str]:
        """Run margin close in a new session, which has only the terminal given."""
        controller, device = os.openpty()
        try:
            wrapper = [sys.executable, "-c", WITH_TERMINAL, str(device)]
            return subprocess.run(
                [*(wrapper if terminal else []), "margin", "close"],
                env={**self.margin.env, "FAKE_FZF_PICK": words},
                capture_output=True,
                text=True,
                check=False,
                timeout=12,
                start_new_session=True,
                pass_fds=(device,),
            )
        finally:
            os.close(controller)
            os.close(device)

    def active_ids(self) -> list[str]:
        lines = self.margin.run("list").stdout.splitlines()[1:]
        return [line.split()[0] for line in lines]

    def test_closes_every_picked_document(self) -> None:
        self.serve("alpha", "beta", "gamma")

        result = self.close_picking("alpha gamma")

        self.assertEqual((result.returncode, result.stderr), (0, ""))
        self.assertEqual(self.active_ids(), ["@2"])

    def test_picking_nothing_closes_nothing(self) -> None:
        self.serve("alpha")

        result = self.close_picking("missing")

        self.assertEqual((result.returncode, result.stderr), (0, ""))
        self.assertEqual(self.active_ids(), ["@1"])

    def test_no_active_documents_skips_fzf(self) -> None:
        self.margin.env["MARGIN_FZF_PATH"] = str(self.root / "missing-fzf")

        result = self.margin.run("close")

        self.assertIn("no active documents", result.stderr)

    def test_missing_fzf_is_reported(self) -> None:
        self.serve("alpha")
        self.margin.env["MARGIN_FZF_PATH"] = str(self.root / "missing-fzf")

        result = self.close_picking("alpha")

        self.assertEqual(result.returncode, 1)
        self.assertIn("fzf could not run", result.stderr)
        self.assertEqual(self.active_ids(), ["@1"])

    def test_without_a_terminal_reports_instead_of_waiting(self) -> None:
        self.serve("alpha")

        result = self.close_picking("alpha", terminal=False)

        self.assertEqual(result.returncode, 1)
        self.assertIn("no terminal", result.stderr)
        self.assertEqual(self.active_ids(), ["@1"])


if __name__ == "__main__":
    _ = unittest.main()
