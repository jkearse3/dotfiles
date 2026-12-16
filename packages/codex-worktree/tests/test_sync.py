"""Exercise the installed CLI against isolated Git and Codex homes."""

from __future__ import annotations

import os
import subprocess
import tempfile
import tomllib
import unittest
from pathlib import Path
from typing import cast, final, override

SKILL = ".agents/skills/example/SKILL.md"


@final
class SyncTests(unittest.TestCase):
    main: Path
    linked: Path
    env: dict[str, str]
    config: Path

    @override
    def setUp(self) -> None:
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name).resolve()
        self.main = root / "main"
        self.linked = root / "linked tree"
        self.config = root / "codex/config.toml"
        self.config.parent.mkdir()
        self.env = os.environ | {
            "HOME": str(root),
            "GIT_CONFIG_GLOBAL": os.devnull,
            "CODEX_HOME": str(self.config.parent),
            "XDG_STATE_HOME": str(root / "state"),
        }
        (self.main / SKILL).parent.mkdir(parents=True)
        _ = (self.main / SKILL).write_text("test")
        _ = self.command("git", "init")
        _ = self.command("git", "add", ".")
        _ = self.command(
            "git",
            "-c",
            "user.email=t@example.org",
            "-c",
            "user.name=T",
            "commit",
            "-m",
            "test",
        )
        _ = self.command("git", "worktree", "add", "--detach", str(self.linked))
        _ = self.config.write_text(
            f'# keep\n[[skills.config]]\npath = "{self.main / SKILL}"\nenabled = false\n\n[[skills.config]]\nname = "other"\nenabled = true\n'
        )

    def command(self, *args: str, cwd: Path | None = None) -> str:
        result = subprocess.run(
            args,
            check=False,
            cwd=self.main if cwd is None else cwd,
            env=self.env,
            capture_output=True,
            text=True,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout

    def entries(self) -> list[dict[str, object]]:
        return cast(
            list[dict[str, object]],
            tomllib.loads(self.config.read_text())["skills"]["config"],
        )

    def test_sync_and_reenable(self) -> None:
        original = self.config.read_bytes()
        for action in ("status", "sync"):
            self.assertIn(
                f"Codex config: ignore skill {self.linked / SKILL}",
                self.command("codex-worktree", action),
            )
            self.assertEqual(self.config.read_bytes(), original)
        self.assertFalse(Path(self.env["XDG_STATE_HOME"]).exists())
        _ = self.command("codex-worktree", "sync", "--apply", cwd=self.linked)
        self.assertEqual(
            self.entries()[1], {"path": str(self.linked / SKILL), "enabled": False}
        )
        self.assertIn("# keep", self.config.read_text())
        self.assertEqual(self.command("codex-worktree", "status"), "No changes\n")
        _ = self.config.write_text(
            self.config.read_text().replace("enabled = false", "enabled = true", 1)
        )
        output = self.command("codex-worktree", "sync", "--apply")
        self.assertIn(f"Codex config: enable skill {self.linked / SKILL}", output)
        self.assertEqual(self.entries()[1]["enabled"], True)
        _ = self.config.write_text(
            "[[skills.config]]"
            + self.config.read_text().split("[[skills.config]]", 2)[2]
        )
        output = self.command("codex-worktree", "sync", "--apply")
        self.assertIn(
            f"Codex config: remove skill override {self.linked / SKILL}", output
        )
        self.assertEqual(self.entries(), [{"name": "other", "enabled": True}])

    def test_sync_reports_missing_source_instead_of_ignoring_skill(self) -> None:
        (self.main / SKILL).unlink()
        self.assertEqual(
            self.command("codex-worktree", "sync", "--apply"),
            f"Codex config: skip missing source skill {self.main / SKILL}\n",
        )

    def test_automatic_sync_only_targets_new_checkout(self) -> None:
        other = self.main.parent / "other"
        _ = self.command(
            "git",
            "config",
            "hook.codex-worktree.command",
            "codex-worktree post-checkout",
        )
        _ = self.command("git", "config", "hook.codex-worktree.event", "post-checkout")
        _ = self.command("git", "worktree", "add", "--detach", str(other))
        self.assertEqual(self.entries()[1]["path"], str(other / SKILL))
        self.assertEqual(len(self.entries()), 3)
        result = subprocess.run(
            ["codex-worktree", "prepare", str(self.linked)],
            cwd=self.main,
            env=self.env,
            capture_output=True,
            text=True,
            check=True,
        )
        self.assertEqual(result.stdout, "")
        self.assertEqual(
            result.stderr, f"Codex config: ignore skill {self.linked / SKILL}\n"
        )
        self.assertEqual(len(self.entries()), 4)

    def test_prune_keeps_edited_copies(self) -> None:
        _ = self.command("codex-worktree", "sync", "--apply")
        copied = self.config.read_text()
        _ = self.command("git", "worktree", "remove", str(self.linked))
        self.assertIn("prune ", self.command("codex-worktree", "prune"))
        self.assertEqual(self.config.read_text(), copied)
        _ = self.config.write_text(copied.replace("false", "true"))
        self.assertIn("keep edited", self.command("codex-worktree", "prune", "--apply"))
        self.assertEqual(len(self.entries()), 3)
        _ = self.config.write_text(copied)
        _ = self.command("codex-worktree", "prune", "--apply")
        self.assertEqual(len(self.entries()), 2)
        self.assertEqual(self.entries()[0]["path"], str(self.main / SKILL))

    def test_empty_workspace_and_lost_history(self) -> None:
        (self.linked / SKILL).unlink()
        _ = self.command("codex-worktree", "prepare", str(self.linked))
        self.assertEqual(self.entries()[1]["path"], str(self.linked / SKILL))
        _ = self.command("git", "worktree", "remove", "--force", str(self.linked))
        self.env["XDG_STATE_HOME"] += "-empty"
        original = self.config.read_bytes()
        _ = self.command("codex-worktree", "prune", "--apply")
        self.assertEqual(self.config.read_bytes(), original)

    def test_registered_but_unavailable_worktree(self) -> None:
        _ = self.command("codex-worktree", "sync", "--apply")
        original = self.config.read_bytes()
        _ = self.linked.rename(self.linked.with_name("moved"))
        _ = self.command("codex-worktree", "prune", "--apply")
        self.assertEqual(self.config.read_bytes(), original)

    def test_reused_path_and_unrelated_settings(self) -> None:
        unrelated = self.linked.with_name("linked tree suffix") / SKILL
        with self.config.open("a") as stream:
            _ = stream.write(
                f'[[skills.config]]\npath="{unrelated}"\nenabled=false\n[projects."example"]\ntrust_level="trusted"\n'
            )
        _ = self.command("codex-worktree", "sync", "--apply")
        _ = self.command("git", "worktree", "remove", str(self.linked))
        self.linked.mkdir()
        original = self.config.read_bytes()
        self.assertIn(
            "keep existing", self.command("codex-worktree", "prune", "--apply")
        )
        self.assertEqual(self.config.read_bytes(), original)
        self.assertEqual(self.entries()[-1]["path"], str(unrelated))
        self.assertIn('trust_level="trusted"', self.config.read_text())

    def test_replaced_checkout_belongs_to_another_repository(self) -> None:
        _ = self.linked.rename(self.linked.with_name("moved"))
        _ = self.command("git", "clone", str(self.main), str(self.linked))
        _ = self.config.write_text(
            f'[[skills.config]]\npath="{self.linked / SKILL}"\nenabled=false\n'
        )
        original = self.config.read_bytes()
        _ = self.command("codex-worktree", "sync", "--apply")
        self.assertEqual(self.config.read_bytes(), original)

    def test_removed_nested_worktree_is_left_to_prune(self) -> None:
        nested = self.linked / "nested"
        _ = self.command("git", "worktree", "add", "--detach", str(nested))
        _ = self.command("codex-worktree", "sync", "--apply")
        _ = self.command("git", "worktree", "remove", str(nested))
        _ = self.config.write_text(self.config.read_text().replace("false", "true"))
        original = self.config.read_bytes()
        _ = self.command("codex-worktree", "sync", "--apply")
        self.assertEqual(self.config.read_bytes(), original)
        self.assertIn("keep edited", self.command("codex-worktree", "prune"))

    def test_config_without_trailing_newline(self) -> None:
        _ = self.config.write_text(
            f'[[skills.config]]\npath="{self.main / SKILL}"\nenabled=false'
        )
        _ = self.command("codex-worktree", "sync", "--apply")
        self.assertEqual(self.entries()[1]["path"], str(self.linked / SKILL))
