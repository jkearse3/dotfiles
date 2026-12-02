"""repo: its add, remove, list, rename, and migrate subcommands.

The tests also cover how other commands treat registered and unregistered
repositories.
"""

from __future__ import annotations

import fcntl
import json
import shlex
import shutil
import subprocess
from collections.abc import Callable
from pathlib import Path
from typing import cast, final

from .support import (
    CLI,
    LOCAL_APP,
    UNRELATED_SESSION,
    UNRELATED_SPACE,
    WorktreesTestCase,
    herdr_space,
)


@final
class RepoTests(WorktreesTestCase):
    # repositories

    def old_registry(self) -> Path:
        return self.root / "config" / "worktrees" / "repositories"

    def write_registry(self, text: str) -> None:
        self.registry().parent.mkdir(parents=True, exist_ok=True)
        _ = self.registry().write_text(text)

    def registry_entries(self) -> dict[str, dict[str, object]]:
        return cast(
            dict[str, dict[str, object]],
            json.loads(self.registry().read_text())["repositories"],
        )

    def repo_list(self, cwd: Path | None = None) -> list[str]:
        return self.run_ok("repo", "list", cwd=cwd).stdout.splitlines()

    def test_new_registers_its_repository_once(self) -> None:
        first = self.run_ok("new", "a1")
        second = self.run_ok("new", "a2")

        self.assertIn(
            f"Registered {self.repo} as repo, so its worktrees are managed",
            first.stderr,
        )
        self.assertNotIn("Registered", second.stderr)
        self.assertEqual(self.repo_list(), [f"repo  {self.repo}"])

    def test_new_refuses_a_name_an_outside_worktree_or_the_main_checkout_has(
        self,
    ) -> None:
        _ = self.add_outside_worktree()

        taken = self.run_cli("new", "side")
        main = self.run_cli("new", "default")

        self.assertEqual(taken.returncode, 1)
        self.assertIn(
            f"{self.repo_name}/side already exists; open it with: worktrees open {self.repo_name}/side",
            taken.stderr,
        )
        self.assertEqual(main.returncode, 1)
        self.assertIn(
            "default names this repository's main checkout; choose another name",
            main.stderr,
        )

    def test_repo_add_from_a_worktree_registers_its_main_checkout_once(self) -> None:
        _ = self.run_ok("new", "a1")
        self.registry().unlink()
        inside = self.worktree / "sub"
        inside.mkdir()

        added = self.run_ok("repo", "add", cwd=inside)
        again = self.run_ok("repo", "add", str(self.repo), cwd=self.root)

        self.assertEqual(
            added.stdout,
            f"Registered {self.repo} as repo, so its worktrees are managed\n",
        )
        self.assertEqual(again.stdout, f"{self.repo} is already registered as repo\n")
        self.assertEqual(self.repo_list(cwd=self.root), [f"repo  {self.repo}"])

    def test_repo_add_outside_a_repository_says_how_to_name_one(self) -> None:
        result = self.run_cli("repo", "add", cwd=self.root)

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            "is not in a jj repository; run worktrees repo add inside the repository, or give its path",
            result.stderr,
        )
        self.assertFalse(self.registry().exists())

    def test_registry_names_repositories_and_spells_home_with_a_tilde(self) -> None:
        home_repo = self.init_repository(self.root / "home" / "proj")

        _ = self.run_ok("repo", "add", cwd=home_repo)
        _ = self.run_ok("repo", "add", "--name", "mine")

        self.assertEqual(
            self.registry().read_text(),
            '{\n  "repositories": {\n    "proj": {\n      "path": "~/proj"\n    },\n'
            + f'    "mine": {{\n      "path": "{self.repo}"\n    }}\n  }}\n}}\n',
        )
        self.assertEqual(self.repo_list(), [f"proj  {home_repo}", f"mine  {self.repo}"])
        self.assertEqual(self.run_ok("repo", "list", "--names").stdout, "proj\nmine\n")
        _ = self.run_ok("repo", "remove", "~/proj")
        self.assertEqual(list(self.registry_entries()), ["mine"])

    def test_registry_keeps_order_and_unknown_keys_and_fields(self) -> None:
        home_repo = self.init_repository(self.root / "home" / "proj")
        self.write_registry(
            '{"zeta": 1, "repositories": {"proj": {"color": "red", "path": "~/proj"}}, "alpha": [true]}'
        )

        _ = self.run_ok("repo", "add")
        _ = self.run_ok("repo", "remove", "proj", cwd=home_repo)
        _ = self.run_ok("repo", "add", cwd=home_repo)

        self.assertEqual(
            json.loads(self.registry().read_text()),
            {
                "zeta": 1,
                "repositories": {
                    "repo": {"path": str(self.repo)},
                    "proj": {"path": "~/proj"},
                },
                "alpha": [True],
            },
        )
        self.assertEqual(
            list(json.loads(self.registry().read_text())),
            ["zeta", "repositories", "alpha"],
        )
        self.write_registry(
            '{"repositories": {"proj": {"color": "red", "path": "~/proj"}}}'
        )
        _ = self.run_ok("repo", "add")
        self.assertEqual(
            self.registry_entries(),
            {
                "proj": {"color": "red", "path": "~/proj"},
                "repo": {"path": str(self.repo)},
            },
        )

    def test_registry_writes_new_text_as_is_and_keeps_untouched_keys_and_values(
        self,
    ) -> None:
        home_repo = self.init_repository(self.root / "home" / "café")
        self.write_registry(
            '{"th\\u00e9": ["Zo\\u00eb", {"by": "Ünal", "n": 1.50e3}], "repositories": {}}'
        )

        _ = self.run_ok("repo", "add", "--name", "c<a>fe", cwd=home_repo)

        self.assertEqual(
            self.registry().read_bytes().decode("utf-8"),
            '{\n  "th\\u00e9": [\n    "Zo\\u00eb",\n    {\n      "by": "Ünal",\n'
            + '      "n": 1.50e3\n    }\n  ],\n'
            + '  "repositories": {\n    "c<a>fe": {\n      "path": "~/café"\n'
            + "    }\n  }\n}\n",
        )

    def test_registry_written_through_a_symlink_keeps_it_and_locks_beside_its_target(
        self,
    ) -> None:
        target = self.root / "managed" / "repositories.json"
        target.parent.mkdir()
        _ = target.write_text("{}\n")
        self.registry().parent.mkdir(parents=True)
        self.registry().symlink_to(target)

        _ = self.run_ok("repo", "add")

        self.assertTrue(self.registry().is_symlink())
        self.assertEqual(
            json.loads(target.read_text()),
            {"repositories": {"repo": {"path": str(self.repo)}}},
        )
        self.assertTrue((target.parent / "repositories.json.lock").exists())
        self.assertFalse((self.registry().parent / "repositories.json.lock").exists())

    def dangling_registry_link(self) -> Path:
        """Make the registry a symlink to a missing file in another folder.

        Returns that file.
        """
        target = self.root / "managed" / "repositories.json"
        target.parent.mkdir()
        self.registry().parent.mkdir(parents=True)
        self.registry().symlink_to(target)
        return target

    def test_registry_written_through_a_dangling_symlink_creates_its_target(
        self,
    ) -> None:
        target = self.dangling_registry_link()

        _ = self.run_ok("repo", "add")

        self.assertTrue(self.registry().is_symlink())
        self.assertEqual(
            json.loads(target.read_text()),
            {"repositories": {"repo": {"path": str(self.repo)}}},
        )
        self.assertTrue((target.parent / "repositories.json.lock").exists())
        self.assertFalse((self.registry().parent / "repositories.json.lock").exists())

    def test_migrate_converts_through_a_dangling_registry_symlink(self) -> None:
        target = self.dangling_registry_link()
        _ = self.old_registry().write_text(f"{self.repo}\n")

        migrated = self.run_ok("repo", "migrate")
        again = self.run_ok("repo", "migrate")

        self.assertEqual(
            migrated.stdout.splitlines()[0], f"Register {self.repo} as repo"
        )
        self.assertTrue(self.registry().is_symlink())
        self.assertEqual(
            json.loads(target.read_text()),
            {"repositories": {"repo": {"path": str(self.repo)}}},
        )
        self.assertEqual(again.stdout, "Nothing to migrate\n")

    def test_repo_add_waits_for_the_registry_lock_and_keeps_the_entry_added_meanwhile(
        self,
    ) -> None:
        home_repo = self.init_repository(self.root / "home" / "proj")
        _ = self.run_ok("repo", "add", cwd=home_repo)
        before = self.registry().read_text()

        with (self.registry().parent / "repositories.json.lock").open("a") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            waiting = subprocess.Popen(
                [CLI, "repo", "add"],
                cwd=self.repo,
                env=self.env,
                text=True,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
            )
            self.addCleanup(waiting.wait)
            self.addCleanup(waiting.kill)
            # Unlocked, repo add finishes well within this; a slow start only
            # makes the check weaker, never fail.
            with self.assertRaises(
                subprocess.TimeoutExpired,
                msg="repo add finished while the registry was locked",
            ):
                _ = waiting.wait(timeout=3)
            self.assertEqual(self.registry().read_text(), before)
            # Another edit lands while repo add waits; repo add must read the
            # registry only once it holds the lock.
            document = json.loads(before)
            document["repositories"]["other"] = {"path": "~/other"}
            self.write_registry(json.dumps(document))
        stdout, stderr = waiting.communicate(timeout=120)

        self.assertEqual(waiting.returncode, 0, stderr)
        self.assertEqual(
            stdout, f"Registered {self.repo} as repo, so its worktrees are managed\n"
        )
        self.assertEqual(
            self.registry_entries(),
            {
                "proj": {"path": "~/proj"},
                "other": {"path": "~/other"},
                "repo": {"path": str(self.repo)},
            },
        )

    def test_a_registry_breaking_its_rules_fails_every_command(self) -> None:
        link = self.root / "link"
        link.symlink_to(self.repo)
        cases = [
            (
                "{",
                "it is not valid JSON: unexpected end of JSON input at line 1, column 1",
            ),
            ("[]", "it must hold a JSON object"),
            ('{"repositories": []}', '"repositories" must be an object'),
            (
                '{"repositories": {"r": "~/r"}}',
                'repository "r" must be an object with a string "path"',
            ),
            (
                '{"repositories": {"r": {"path": 1}}}',
                'repository "r" must be an object with a string "path"',
            ),
            (
                '{"repositories": {"-r": {"path": "~/r"}}}',
                'repository name "-r" must be one path component',
            ),
            (
                '{"repositories": {"a/b": {"path": "~/r"}}}',
                'repository name "a/b" must be one path component',
            ),
            (
                '{"repositories": {"r": {"path": "~/x"}, "r": {"path": "~/y"}}}',
                'key "r" appears more than once in one object',
            ),
            (
                '{"repositories": {"r": {"path": "~/x", "path": "~/y"}}}',
                'key "path" appears more than once in one object',
            ),
            (
                '{"repositories": {}, "x": [{"k": 1, "k": 2}]}',
                'key "k" appears more than once in one object',
            ),
            (
                '{"repositories": {"r": {"path": "~/x"}, "r": {"path": "~/y"},}}',
                "it is not valid JSON: invalid character '}' looking for beginning of "
                + "object key string at line 1, column 62",
            ),
            (
                '{\n  "repositories": {\n    "r": {"path": "~/r"},\n  }\n}',
                "it is not valid JSON: invalid character '}' looking for beginning of "
                + "object key string at line 4, column 3",
            ),
            (
                '{"repositories": {}, "é": [NaN]}',
                "it is not valid JSON: invalid character 'N' looking for beginning of "
                + "value at line 1, column 28",
            ),
            (
                '{"repositories": {"a\\u200b\\u0085b": {"path": 1}}}',
                'repository "a\\u200b\\u0085b" must be an object with a string "path"',
            ),
            (
                json.dumps(
                    {
                        "repositories": {
                            "a": {"path": str(self.repo)},
                            "b": {"path": str(link)},
                        }
                    }
                ),
                f'repositories "a" and "b" name the same folder, {self.repo}',
            ),
        ]
        for text, problem in cases:
            with self.subTest(text=text):
                self.write_registry(text)

                listed = self.run_cli("list")
                added = self.run_cli("repo", "add")

                for result in (listed, added):
                    self.assertEqual(result.returncode, 1, result.stdout)
                    self.assertIn(
                        f"the registry {self.registry()} is invalid: {problem}",
                        result.stderr,
                    )
                self.assertEqual(self.registry().read_text(), text)

    def test_only_an_old_registry_refuses_every_command_but_migrate(self) -> None:
        self.old_registry().parent.mkdir(parents=True)
        _ = self.old_registry().write_text(f"{self.repo}\n")
        message = (
            f"the registry {self.old_registry()} is in the old format; preview the change with: "
            + "worktrees repo migrate --dry-run; then run: worktrees repo migrate"
        )

        results = [
            self.run_cli(*command)
            for command in (["list"], ["new", "a1"], ["repo", "add"], ["repo", "list"])
        ]

        for result in results:
            self.assertEqual(result.returncode, 1, result.stdout)
            self.assertIn(message, result.stderr)
        self.assertEqual(
            sorted(path.name for path in self.old_registry().parent.iterdir()),
            ["repositories"],
        )
        self.assertEqual(self.old_registry().read_text(), f"{self.repo}\n")
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertEqual(self.rex_calls(), [])
        _ = self.run_ok("list", "--help")

    def test_labels_use_the_repository_name_and_folders_keep_their_paths(self) -> None:
        home_repo = self.init_repository(self.root / "home" / "projects" / "x")

        _ = self.run_ok("repo", "add", cwd=home_repo)
        created = self.run_ok("new", "a1", cwd=home_repo)
        _ = self.run_ok("open", "a1", cwd=home_repo)

        folder = self.root / "home" / ".worktrees" / "projects" / "x" / "a1"
        self.assertEqual(created.stdout, f"{folder}\n")
        self.assertEqual(
            [(row["label"], row["path"]) for row in self.ls_json()],
            [("x/a1", str(folder))],
        )
        self.assertEqual(self.sessions()[-1]["label"], "x/a1")
        self.assertEqual(
            self.run_ok("list", "--names", cwd=home_repo).stdout, "a1\nx/a1\n"
        )

    def test_repo_add_names_a_repository_and_keeps_an_existing_name(self) -> None:
        added = self.run_ok("repo", "add", "--name", "mine")
        same = self.run_ok("repo", "add", "--name", "mine")
        bare = self.run_ok("repo", "add")
        other = self.run_cli("repo", "add", "--name", "theirs")

        self.assertEqual(
            added.stdout,
            f"Registered {self.repo} as mine, so its worktrees are managed\n",
        )
        for result in (same, bare):
            self.assertEqual(
                result.stdout, f"{self.repo} is already registered as mine\n"
            )
        self.assertEqual(other.returncode, 1)
        self.assertIn(
            f"{self.repo} is already registered as mine; rename it with: worktrees repo rename mine theirs",
            other.stderr,
        )
        self.assertEqual(self.registry_entries(), {"mine": {"path": str(self.repo)}})
        _ = self.run_ok("new", "a1")
        self.assertEqual([row["label"] for row in self.ls_json()], ["mine/a1"])

    def test_repo_add_refuses_a_name_breaking_the_name_rule(self) -> None:
        for name in ("-x", "a/b", ".."):
            with self.subTest(name=name):
                result = self.run_cli("repo", "add", f"--name={name}")

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(
                    f'repository name "{name}" must be one path component that does not start with -',
                    result.stderr,
                )
        self.assertFalse(self.registry().exists())

    def test_repo_add_moves_a_name_whose_folder_is_gone(self) -> None:
        gone = self.root / "gone"
        self.write_registry(
            json.dumps(
                {
                    "repositories": {
                        "repo": {"path": str(gone), "color": "red"},
                        "last": {"path": "~/last"},
                    }
                }
            )
        )
        _ = self.add_outside_worktree()

        result = self.run_ok("repo", "add")

        self.assertEqual(result.stdout, f"Moved repo from {gone} to {self.repo}\n")
        self.assertEqual(
            self.registry_entries(),
            {
                "repo": {"path": str(self.repo), "color": "red"},
                "last": {"path": "~/last"},
            },
        )
        self.assertEqual(list(self.registry_entries()), ["repo", "last"])
        self.assertEqual([row["label"] for row in self.ls_json()], ["repo/side"])

    def test_repo_add_and_new_refuse_a_name_another_repository_has(self) -> None:
        someone = self.init_repository(self.root / "someone" / "repo")
        _ = self.run_ok("repo", "add", cwd=someone)
        registry = self.registry().read_text()

        added = self.run_cli("repo", "add")
        added_by_path = self.run_cli("repo", "add", str(self.repo), cwd=self.root)
        created = self.run_cli("new", "a1")

        suggested = f"worktrees repo add --name {self.root.name}-repo"
        self.assertEqual(added.returncode, 1)
        self.assertIn(
            f"repo already names the repository {someone}; register this one under another name with: {suggested}\n",
            added.stderr,
        )
        self.assertIn(f"with: {suggested} {self.repo}\n", added_by_path.stderr)
        self.assertEqual(created.returncode, 1)
        self.assertIn(
            f"with: {suggested}; then run: worktrees new a1\n", created.stderr
        )
        self.assertEqual(self.registry().read_text(), registry)
        self.assertEqual(self.workspace_names(), ["default"])
        self.assertFalse((self.root / "home" / ".worktrees").exists())

        _ = self.run_ok("repo", "add", "--name", f"{self.root.name}-repo")
        _ = self.run_ok("new", "a1")
        self.assertEqual(
            [row["label"] for row in self.ls_json()], [f"{self.root.name}-repo/a1"]
        )

    def test_repo_add_refuses_a_name_too_long_for_an_existing_worktrees_label(
        self,
    ) -> None:
        _ = self.add_outside_worktree("w")
        fits = "n" * 126  # n.../w is 128 bytes
        too_long = "n" * 127

        refused = self.run_cli("repo", "add", "--name", too_long)
        added = self.run_ok("repo", "add", "--name", fits)

        self.assertEqual(refused.returncode, 1, refused.stdout)
        self.assertIn(
            f"{too_long}/w is 129 bytes; Rex session labels hold at most 128; "
            + "register the repository under a shorter name with: worktrees repo add --name NAME",
            refused.stderr,
        )
        self.assertIn(f"as {fits}", added.stdout)
        self.assertEqual(list(self.registry_entries()), [fits])

    def test_list_shows_worktrees_outside_the_worktrees_folder_but_not_the_main_checkout(
        self,
    ) -> None:
        _ = self.run_ok("repo", "add")
        folder = self.add_outside_worktree()

        rows = self.ls_json()

        self.assertEqual(
            [(row["label"], row["path"]) for row in rows],
            [(f"{self.repo_name}/side", str(folder))],
        )

    def test_open_close_and_remove_act_on_a_worktree_outside_the_worktrees_folder(
        self,
    ) -> None:
        _ = self.run_ok("repo", "add")
        folder = self.add_outside_worktree()

        opened = self.run_ok("open", "side")
        self.assertEqual(opened.stdout, f"{folder}\n")
        self.assertIn(
            ["new", f"{self.repo_name}/side", "--cwd", str(folder), "--json"],
            self.rex_calls(),
        )
        _ = self.run_ok("close", "side")
        _ = self.run_ok("remove", "side")

        self.assertFalse(folder.exists())
        self.assertNotIn("side", self.workspace_names())

    def test_list_leaves_out_a_worktree_whose_folder_is_gone(self) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("new", "a2")
        shutil.rmtree(self.worktree)

        self.assertEqual(
            [row["label"] for row in self.ls_json()], [f"{self.repo_name}/a2"]
        )

    def test_an_unregistered_repository_is_named_wherever_its_worktrees_are_missing(
        self,
    ) -> None:
        _ = self.add_outside_worktree()
        hint = f"{self.repo} is not registered, so its worktrees are not managed; register it with: worktrees repo add"

        listed = self.run_ok("list")
        picked = self.run_cli("open", FAKE_FZF_PICK="side")
        bare = self.run_cli("open", "side")
        bare_rex_calls = self.rex_calls()
        outside = self.run_ok("list", cwd=self.root)

        self.assertEqual(listed.stdout, "")
        self.assertIn(hint, listed.stderr)
        self.assertIn(hint, picked.stderr)
        self.assertEqual(bare.returncode, 1)
        self.assertIn(hint, bare.stderr)
        self.assertEqual(bare_rex_calls, [])
        self.assertNotIn("not registered", outside.stderr)

    def test_unreadable_registered_repositories_are_skipped_with_a_warning(
        self,
    ) -> None:
        self.new_worktree()
        gone = self.root / "gone"
        plain = self.root / "plain"
        plain.mkdir()
        entries = {
            **self.registry_entries(),
            "gone": {"path": str(gone)},
            "plain": {"path": str(plain)},
        }
        self.write_registry(json.dumps({"repositories": entries}))

        result = self.run_ok("list", "--json")

        self.assertEqual(
            [row["label"] for row in json.loads(result.stdout)], [self.label]
        )
        for name, folder, reason in (
            ("gone", gone, "it does not exist"),
            ("plain", plain, "it is not a jj repository"),
        ):
            self.assertIn(
                f"warning: skipping registered repository {folder}: {reason}; unregister it with: worktrees repo remove {name}",
                result.stderr,
            )
        _ = self.run_ok("repo", "remove", "gone")
        self.assertEqual(self.repo_list(), [f"repo   {self.repo}", f"plain  {plain}"])

    def test_repo_remove_lists_the_worktrees_it_stops_managing(self) -> None:
        self.new_worktree()
        _ = self.run_ok("new", "a2")

        result = self.run_ok("repo", "remove", "repo", cwd=self.root)

        self.assertEqual(
            result.stdout.splitlines(),
            [
                f"Unregistered {self.repo}",
                "Its 2 worktrees are no longer managed; they stay on disk with their work:",
                f"  {self.label}  {self.worktree}  (open in 1 Rex session, which stays open)",
                f"  {self.repo_name}/a2  {self.worktree.parent / 'a2'}",
                f"To manage them again, run: worktrees repo add --name repo {self.repo}",
            ],
        )
        self.assertEqual(len(self.sessions()), 2)
        self.assertTrue(self.worktree.exists())
        self.assertEqual(
            json.loads(self.run_ok("list", "--json", cwd=self.root).stdout), []
        )

    def test_repo_alone_prints_its_help_and_refuses_an_unknown_subcommand(
        self,
    ) -> None:
        alone = self.run_ok("repo")
        unknown = self.run_cli("repo", "remve")

        self.assertEqual(alone.stdout, self.run_ok("repo", "--help").stdout)
        self.assertIn("worktrees repo [command]", alone.stdout)
        self.assertEqual(unknown.returncode, 2)
        self.assertEqual(
            unknown.stderr,
            'worktrees: unknown command "remve"; did you mean remove?\n'
            + "Run 'worktrees repo --help' for usage.\n",
        )

    def test_repo_remove_refuses_a_repository_that_is_not_registered(self) -> None:
        result = self.run_cli("repo", "remove")

        self.assertEqual(result.returncode, 1)
        self.assertIn(
            f"{self.repo} is not registered; see the registered repositories with: worktrees repo list",
            result.stderr,
        )
        by_name = self.run_cli("repo", "remove", "nope")
        self.assertEqual(by_name.returncode, 1)
        self.assertIn(
            "no repository is registered as nope; see the registered repositories",
            by_name.stderr,
        )

    # migrate

    def old_registry_repository(
        self, relative: str, worktree: str
    ) -> tuple[Path, Path]:
        """Create repository ~/RELATIVE with a worktree WORKTREE where jjx would put it.

        The repository is listed in the old registry. Returns the main checkout
        and the worktree's folder.
        """
        checkout = self.init_repository(self.root / "home" / relative)
        folder = self.root / "home" / ".worktrees" / relative / worktree
        folder.parent.mkdir(parents=True, exist_ok=True)
        _ = self.jj(checkout, "workspace", "add", "--name", worktree, str(folder))
        self.old_registry().parent.mkdir(parents=True, exist_ok=True)
        with self.old_registry().open("a") as file:
            _ = file.write(f"~/{relative}\n")
        return checkout, folder

    def test_migrate_names_clashing_folders_and_relabels_path_based_sessions_and_spaces(
        self,
    ) -> None:
        _, folder_a = self.old_registry_repository("projects/a/x", "w1")
        _, folder_b = self.old_registry_repository("projects/b/x", "w2")
        self.set_rex(
            sessions=[
                UNRELATED_SESSION,
                {"session_id": "session:a", "label": "projects/a/x/w1"},
                {"session_id": "session:b", "label": "projects/b/x/w2"},
            ],
            clients=[LOCAL_APP],
        )
        self.set_herdr(
            spaces=[
                UNRELATED_SPACE,
                herdr_space("spca", "projects/a/x/w1", str(folder_a)),
            ]
        )
        old_registry = self.old_registry().read_text()
        changes = [
            "Register ~/projects/a/x as x",
            "Register ~/projects/b/x as b-x",
            f"Stop reading {self.old_registry()}, which stays as it is and can be deleted",
            "Rename Rex session projects/a/x/w1 to x/w1",
            "Rename Rex session projects/b/x/w2 to b-x/w2",
            "Rename Herdr space projects/a/x/w1 to x/w1",
        ]

        dry = self.run_ok("repo", "migrate", "--dry-run")

        self.assertEqual(
            dry.stdout.splitlines(), [*changes, "Dry run; nothing changed."]
        )
        self.assertEqual(dry.stderr, "")
        self.assertFalse(self.registry().exists())
        self.assertEqual([call for call in self.rex_calls() if call[0] != "ls"], [])
        self.assertEqual(self.herdr_actions(), [])

        migrated = self.run_ok("repo", "migrate")

        self.assertEqual(migrated.stdout.splitlines(), changes)
        self.assertEqual(
            self.registry().read_text(),
            '{\n  "repositories": {\n    "x": {\n      "path": "~/projects/a/x"\n    },\n'
            + '    "b-x": {\n      "path": "~/projects/b/x"\n    }\n  }\n}\n',
        )
        self.assertEqual(self.old_registry().read_text(), old_registry)
        self.assertEqual(
            [(session["session_id"], session["label"]) for session in self.sessions()],
            [
                ("session:mine", "dotfiles"),
                ("session:a", "x/w1"),
                ("session:b", "b-x/w2"),
            ],
        )
        self.assertEqual(
            [(space["id"], space["name"]) for space in self.herdr_spaces()],
            [("spcmine", "dotfiles"), ("spca", "x/w1")],
        )
        self.assertEqual(
            [(row["label"], row["path"], row["open"]) for row in self.ls_json()],
            [
                ("b-x/w2", str(folder_b), [{"app": "rex", "id": "session:b"}]),
                (
                    "x/w1",
                    str(folder_a),
                    [{"app": "rex", "id": "session:a"}, {"app": "herdr", "id": "spca"}],
                ),
            ],
        )

        again = self.run_ok("repo", "migrate")
        self.assertEqual(again.stdout, "Nothing to migrate\n")
        self.assertEqual(again.stderr, "")

    def test_migrate_relabels_every_path_based_label_once_then_leaves_one_another_worktree_has(
        self,
    ) -> None:
        _ = self.old_registry_repository("projects/foo", "w")
        _, folder = self.old_registry_repository("foo", "w")
        self.set_rex(
            sessions=[
                {"session_id": "session:deep", "label": "projects/foo/w"},
                {"session_id": "session:top", "label": "foo/w"},
            ],
            clients=[LOCAL_APP],
        )

        migrated = self.run_ok("repo", "migrate")

        self.assertIn("Register ~/foo as home-foo", migrated.stdout)
        self.assertEqual(
            [(session["session_id"], session["label"]) for session in self.sessions()],
            [("session:deep", "foo/w"), ("session:top", "home-foo/w")],
        )

        # A session left under foo/w by an older worktrees now belongs to
        # ~/projects/foo's worktree.
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:late", "label": "foo/w"},
            ],
            clients=[LOCAL_APP],
        )
        again = self.run_ok("repo", "migrate")

        self.assertEqual(again.stdout, "Nothing to migrate\n")
        self.assertIn(
            "left 2 Rex sessions labelled foo/w to worktree foo/w at ~/.worktrees/projects/foo/w, whose label it is; "
            + "if meant for worktree home-foo/w at ~/.worktrees/foo/w, whose old path-based label it was, relabel by hand:\n"
            + "  rex session rename session:deep home-foo/w\n  rex session rename session:late home-foo/w\n",
            again.stderr,
        )
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )
        self.assertTrue(folder.is_dir())

    def test_migrate_converts_without_an_app_and_relabels_it_on_a_later_run(
        self,
    ) -> None:
        _, folder = self.old_registry_repository("projects/x", "w")
        self.set_rex(
            sessions=[{"session_id": "session:x", "label": "projects/x/w"}],
            clients=[LOCAL_APP],
        )
        self.set_herdr(spaces=[herdr_space("spcx", "projects/x/w", str(folder))])

        without_rex = self.run_ok("repo", "migrate", REX_STUB_DOWN="1")
        without_herdr = self.run_ok("repo", "migrate", HERDR_STUB_NO_WINDOW="1")
        done = self.run_ok("repo", "migrate")

        self.assertEqual(
            without_rex.stdout.splitlines()[-1:] + without_rex.stderr.splitlines(),
            [
                "Rename Herdr space projects/x/w to x/w",
                "worktrees: Rex not checked: rex ls --json failed: error: could not connect to the Rex server; "
                + "run worktrees repo migrate again to relabel its sessions",
            ],
        )
        self.assertEqual(
            without_herdr.stdout, "Rename Rex session projects/x/w to x/w\n"
        )
        self.assertEqual(
            without_herdr.stderr,
            "worktrees: Herdr not checked: no window is open; run worktrees repo migrate again to relabel its spaces\n",
        )
        self.assertEqual(done.stdout, "Nothing to migrate\n")
        self.assertEqual(self.registry_entries(), {"x": {"path": "~/projects/x"}})
        self.assertEqual([session["label"] for session in self.sessions()], ["x/w"])
        self.assertEqual([space["name"] for space in self.herdr_spaces()], ["x/w"])

    def test_migrate_refuses_to_relabel_a_surface_without_an_id_but_converts(
        self,
    ) -> None:
        _ = self.old_registry_repository("projects/x", "w")
        self.set_rex(
            sessions=[{"session_id": "", "label": "projects/x/w"}], clients=[LOCAL_APP]
        )

        result = self.run_cli("repo", "migrate")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn("Rex listed a session projects/x/w without an ID", result.stderr)
        self.assertEqual(self.registry_entries(), {"x": {"path": "~/projects/x"}})
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )

    def test_migrate_reports_a_failed_relabel_with_its_hand_command(self) -> None:
        _ = self.old_registry_repository("projects/x", "w")
        self.set_rex(
            sessions=[{"session_id": "session:x", "label": "projects/x/w"}],
            clients=[LOCAL_APP],
        )

        result = self.run_cli("repo", "migrate", REX_STUB_FAIL_RENAME="1")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn("Rename Rex session projects/x/w to x/w", result.stdout)
        self.assertIn(
            "1 Rex session kept a path-based label; rename it by hand:\n"
            + "- Rex session session:x: rex session rename session:x failed: error: the session is busy\n"
            + "  rename it with: rex session rename session:x x/w",
            result.stderr,
        )
        self.assertEqual(self.registry_entries(), {"x": {"path": "~/projects/x"}})

    def test_migrate_refuses_names_it_cannot_generate_and_writes_nothing(self) -> None:
        self.old_registry().parent.mkdir(parents=True)
        _ = self.old_registry().write_text(
            "# mine\n~/p/x\n~/q/x\n~/r/q/x\n~/-dash\n~/p/x/\n"
        )

        result = self.run_cli("repo", "migrate")

        self.assertEqual(result.returncode, 1, result.stdout)
        self.assertIn(
            f"cannot name every repository in {self.old_registry()}:\n"
            + "- ~/r/q/x: q-x already names ~/q/x\n"
            + '- ~/-dash: "-dash" is not one path component that does not start with -\n'
            + f"write {self.registry()} by hand instead",
            result.stderr,
        )
        self.assertEqual(result.stdout, "")
        self.assertFalse(self.registry().exists())

    def test_migrate_warns_about_a_label_too_long_or_a_missing_folder_and_still_converts(
        self,
    ) -> None:
        name = "n" * 127
        _ = self.old_registry_repository("projects/x", name)
        with self.old_registry().open("a") as file:
            _ = file.write("~/gone\n")

        result = self.run_ok("repo", "migrate")

        self.assertIn(
            "Register ~/projects/x as x\nRegister ~/gone as gone\n", result.stdout
        )
        self.assertIn(
            f"worktrees: warning: x/{name} is 129 bytes; Rex session labels hold at most 128, "
            + f"so give it a name of at most 126 bytes with: worktrees rename x/{name} NEW",
            result.stderr,
        )
        self.assertIn(
            "worktrees: warning: skipping registered repository ~/gone: it does not exist; "
            + "unregister it with: worktrees repo remove gone",
            result.stderr,
        )
        self.assertEqual(
            self.registry_entries(),
            {"x": {"path": "~/projects/x"}, "gone": {"path": "~/gone"}},
        )

    def test_migrate_relabels_only_in_apps_whose_label_limit_the_current_label_fits(
        self,
    ) -> None:
        name = "n" * 127
        _, folder = self.old_registry_repository("projects/x", name)
        path_label = f"projects/x/{name}"
        self.set_rex(
            sessions=[{"session_id": "session:x", "label": path_label}],
            clients=[LOCAL_APP],
        )
        self.set_herdr(spaces=[herdr_space("spcx", path_label, str(folder))])
        warning = (
            f"worktrees: warning: x/{name} is 129 bytes; Rex session labels hold at most 128, "
            + f"so give it a name of at most 126 bytes with: worktrees rename x/{name} NEW"
        )

        migrated = self.run_ok("repo", "migrate")

        self.assertIn(f"Rename Herdr space {path_label} to x/{name}\n", migrated.stdout)
        self.assertNotIn("Rename Rex session", migrated.stdout)
        self.assertIn(warning, migrated.stderr)
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )
        self.assertEqual(
            [session["label"] for session in self.sessions()], [path_label]
        )
        self.assertEqual(
            [space["name"] for space in self.herdr_spaces()], [f"x/{name}"]
        )

        # A later run, which does not convert, still warns about the session it leaves.
        again = self.run_ok("repo", "migrate")

        self.assertEqual(again.stdout, "Nothing to migrate\n")
        self.assertIn(warning, again.stderr)
        self.assertEqual(
            [call for call in self.rex_calls() if call[0] == "session"], []
        )
        self.assertEqual(
            [session["label"] for session in self.sessions()], [path_label]
        )

    def test_migrate_with_nothing_registered_has_nothing_to_migrate(self) -> None:
        result = self.run_ok("repo", "migrate")

        self.assertEqual(result.stdout, "Nothing to migrate\n")
        self.assertFalse(self.registry().exists())
        self.assertEqual(self.rex_calls(), [])

    # repo rename

    def relabel_calls(self) -> list[object]:
        """Return the last command's calls relabelling a Rex session or Herdr space."""
        rex = [call for call in self.rex_calls() if call[:2] == ["session", "rename"]]
        herdr = [
            action for action in self.herdr_actions() if action[0] == "space.rename"
        ]
        return [*rex, *herdr]

    def test_repo_rename_relabels_every_session_and_space_and_keeps_the_entry(
        self,
    ) -> None:
        _ = self.run_ok("new", "a1")
        _ = self.run_ok("open", "a1", "--app", "rex", "--app", "herdr")
        _ = self.run_ok("new", "a2")
        _ = self.run_ok("open", "a2", "--app", "rex")
        self.set_rex(
            sessions=[
                *self.sessions(),
                {"session_id": "session:dup", "label": "repo/a1"},
                {"session_id": "session:kept", "label": "m/a2"},
                {"session_id": "session:noworktree", "label": "repo/other"},
            ],
            clients=[LOCAL_APP],
        )
        remote = herdr_space("spcremote", "repo/a1", str(self.worktree), machine="vps")
        self.set_herdr(spaces=[*self.herdr_spaces(), remote])
        space_id = str(self.herdr_spaces()[1]["id"])
        self.write_registry(
            json.dumps(
                {
                    "top": 1,
                    "repositories": {
                        "first": {"path": "~/first"},
                        "repo": {"path": str(self.repo), "color": "red"},
                        "last": {"path": "~/last"},
                    },
                }
            )
        )
        git_worktrees = self.git_worktrees()
        paths = [row["path"] for row in self.ls_json()]

        result = self.run_ok("repo", "rename", "repo", "m")

        self.assertEqual(
            result.stdout,
            "Renamed repository repo to m, with 4 Rex sessions and 1 Herdr space\n",
        )
        self.assertEqual(result.stderr, "")
        self.assertEqual(
            json.loads(self.registry().read_text()),
            {
                "top": 1,
                "repositories": {
                    "first": {"path": "~/first"},
                    "m": {"path": str(self.repo), "color": "red"},
                    "last": {"path": "~/last"},
                },
            },
        )
        self.assertEqual(list(self.registry_entries()), ["first", "m", "last"])
        self.assertEqual(
            [session["label"] for session in self.sessions()],
            ["dotfiles", "m/a1", "m/a2", "m/a1", "m/a2", "repo/other"],
        )
        self.assertNotIn(
            ["session", "rename", "session:kept", "m/a2"], self.rex_calls()
        )
        self.assertEqual(
            [(space["id"], space["name"]) for space in self.herdr_spaces()],
            [("spcmine", "dotfiles"), (space_id, "m/a1"), ("spcremote", "repo/a1")],
        )
        self.assertEqual(
            [(row["label"], row["path"]) for row in self.ls_json()],
            [("m/a1", paths[0]), ("m/a2", paths[1])],
        )
        self.assertEqual(self.git_worktrees(), git_worktrees)

    def test_repo_rename_without_a_herdr_window_relabels_rex_alone(self) -> None:
        self.new_worktree()

        result = self.run_ok("repo", "rename", "repo", "m", HERDR_STUB_NO_WINDOW="1")

        self.assertEqual(
            result.stdout, "Renamed repository repo to m, with 1 Rex session\n"
        )
        self.assertEqual(result.stderr, "")
        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", "m/a1"]
        )

    def test_repo_rename_refuses_and_changes_nothing(self) -> None:
        self.new_worktree()
        _ = self.run_ok("open", "a1", "--app", "herdr")
        other = self.init_repository(self.root / "other")
        _ = self.run_ok("repo", "add", cwd=other)
        registry = self.registry().read_text()
        sessions = self.sessions()
        spaces = self.herdr_spaces()
        long_name = "n" * 126  # n.../a1 is 129 bytes

        cases: list[tuple[str, Callable[[], subprocess.CompletedProcess[str]], str]] = [
            (
                "OLD not registered",
                lambda: self.run_cli("repo", "rename", "nope", "m"),
                "no repository is registered as nope; see the registered repositories with: worktrees repo list",
            ),
            (
                "NEW with a slash",
                lambda: self.run_cli("repo", "rename", "repo", "a/b"),
                'repository name "a/b" must be one path component that does not start with -',
            ),
            (
                "NEW starting with -",
                lambda: self.run_cli("repo", "rename", "repo", "--", "-x"),
                'repository name "-x" must be one path component that does not start with -',
            ),
            (
                "NEW taken",
                lambda: self.run_cli("repo", "rename", "repo", "other"),
                f"other already names the repository {other}; choose another name",
            ),
            (
                "label too long",
                lambda: self.run_cli("repo", "rename", "repo", long_name),
                f"{long_name}/a1 is 129 bytes; Rex session labels hold at most 128, "
                + "so give the repository a name of at most 125 bytes",
            ),
            (
                "Rex down",
                lambda: self.run_cli("repo", "rename", "repo", "m", REX_STUB_DOWN="1"),
                "could not connect to the Rex server",
            ),
            (
                "Herdr failing",
                lambda: self.run_cli(
                    "repo", "rename", "repo", "m", HERDR_STUB_BROKEN="1"
                ),
                "herdr-app ls failed: the window did not answer",
            ),
        ]
        for case, run, message in cases:
            with self.subTest(case=case):
                result = run()

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(message, result.stderr)
                self.assertEqual(self.relabel_calls(), [])
                self.assertEqual(self.registry().read_text(), registry)

        for blank in ("repo/a1", "m/a1"):
            with self.subTest(blank=blank):
                self.set_rex(
                    sessions=[*sessions, {"session_id": "", "label": blank}],
                    clients=[LOCAL_APP],
                )

                result = self.run_cli("repo", "rename", "repo", "m")

                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn(
                    f"Rex listed a session {blank} without an ID", result.stderr
                )
                self.assertEqual(self.relabel_calls(), [])
                self.assertEqual(self.registry().read_text(), registry)
        self.set_rex(sessions=sessions, clients=[LOCAL_APP])

        # A folder that exists but holds no jj repository may still have
        # worktrees whose labels would go stale.
        jj_store = self.repo / ".jj"
        hidden_store = self.root / "hidden-jj"
        _ = jj_store.rename(hidden_store)
        try:
            unlistable = self.run_cli("repo", "rename", "repo", "m")
        finally:
            _ = hidden_store.rename(jj_store)
        self.assertEqual(unlistable.returncode, 1, unlistable.stdout)
        self.assertIn(
            f"could not list the worktrees of repo at {self.repo}: it is not a jj repository; nothing changed",
            unlistable.stderr,
        )
        self.assertEqual(self.relabel_calls(), [])
        self.assertEqual(self.registry().read_text(), registry)
        self.assertEqual(self.sessions(), sessions)
        self.assertEqual(self.herdr_spaces(), spaces)

        # A worktree whose own name fills the limit leaves room for no repository name.
        full_name = "n" * 127
        _ = self.add_outside_worktree(full_name)
        no_room = self.run_cli("repo", "rename", "repo", "m")
        self.assertEqual(no_room.returncode, 1, no_room.stdout)
        self.assertIn(
            f"m/{full_name} is 129 bytes; Rex session labels hold at most 128, and /{full_name} alone leaves no room "
            + f"for a repository name; rename the worktree first with: worktrees rename repo/{full_name} NEW",
            no_room.stderr,
        )
        self.assertEqual(self.registry().read_text(), registry)
        self.assertEqual(self.sessions(), sessions)
        self.assertEqual(self.herdr_spaces(), spaces)

    def test_repo_rename_to_its_own_name_changes_nothing(self) -> None:
        self.new_worktree()
        registry = self.registry().read_text()

        result = self.run_ok("repo", "rename", "repo", "repo")

        self.assertEqual(
            result.stdout, "Repository repo already has that name; nothing to rename\n"
        )
        self.assertEqual(self.rex_calls(), [])
        self.assertEqual(self.herdr_calls(), [])
        self.assertEqual(self.registry().read_text(), registry)

    def test_repo_rename_of_a_repository_whose_folder_is_gone_renames_its_entry_alone(
        self,
    ) -> None:
        gone = self.root / "gone"
        self.write_registry(json.dumps({"repositories": {"gone": {"path": str(gone)}}}))

        result = self.run_ok(
            "repo", "rename", "gone", "g", REX_STUB_DOWN="1", HERDR_STUB_BROKEN="1"
        )

        self.assertEqual(
            result.stdout,
            "Renamed repository gone to g; no session or space was renamed\n",
        )
        self.assertEqual(self.registry_entries(), {"g": {"path": str(gone)}})
        self.assertEqual(self.rex_calls(), [])
        self.assertEqual(self.herdr_calls(), [])

    def test_repo_rename_reports_a_space_that_kept_its_label_with_the_command_that_renames_it(
        self,
    ) -> None:
        space_id = self.new_herdr_worktree()
        _ = self.run_ok("open", "a1", "--app", "rex")

        result = self.run_cli("repo", "rename", "repo", "m", HERDR_STUB_FAIL_RENAME="1")

        command = shlex.join(
            [
                "herdr-app",
                "do",
                "space.rename",
                json.dumps({"id": space_id, "name": "m/a1"}, separators=(",", ":")),
            ]
        )
        self.assertEqual(result.returncode, 1, result.stderr)
        self.assertEqual(
            result.stdout, "Renamed repository repo to m, with 1 Rex session\n"
        )
        self.assertIn(
            "1 Herdr space kept a label under repo/, which no worktree has now; rename it by hand:\n"
            + f"- Herdr space {space_id}: herdr-app do space.rename failed: the space is busy\n"
            + f"  rename it with: {command}",
            result.stderr,
        )
        self.assertEqual(self.registry_entries(), {"m": {"path": str(self.repo)}})
        self.assertEqual(
            [session["label"] for session in self.sessions()], ["dotfiles", "m/a1"]
        )

    def test_repo_rename_help_describes_relabelling(self) -> None:
        def help_of(*command: str) -> str:
            return " ".join(self.run_ok(*command, "--help").stdout.split())

        rename = help_of("repo", "rename")

        self.assertIn(
            "Rename a registered repository and relabel its worktrees' Rex sessions and Herdr spaces "
            + "from OLD/<worktree name> to NEW/<worktree name>, in place. "
            + "The registry entry keeps its place, its path, and its other fields; no folder moves.",
            rename,
        )
        self.assertIn(
            "OLD the repository's registered name, as worktrees repo list --names prints it",
            rename,
        )
        self.assertIn(
            "NEW its new name, one path component that does not start with -", rename
        )
        self.assertIn("rename a registered repository and relabel", help_of("repo"))
