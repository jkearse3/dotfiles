"""The fish and zsh completions, run in real shells against the installed worktrees.

The installed worktrees is the one on PATH. Both scripts are cobra's, which
ask worktrees for the candidates, so every test checks the same candidates in
each shell.
"""

from __future__ import annotations

import json
import os
import re
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from typing import final, override

SHELLS = ("fish", "zsh")


def installed_completion(relative: str) -> Path:
    """Return the completion script at RELATIVE under the share folder.

    The share folder is the one beside the worktrees on PATH.
    """
    executable = shutil.which("worktrees")
    if executable is None:
        raise RuntimeError("worktrees is not on PATH")
    # Not resolved, so a profile's bin/worktrees symlink leads to the profile's
    # share folder.
    return Path(executable).parent.parent / "share" / relative


@final
class CompletionTests(unittest.TestCase):
    @override
    def setUp(self) -> None:
        # Resolved, so paths the CLI resolves compare equal on macOS's
        # /var -> /private/var.
        self.root = Path(tempfile.mkdtemp()).resolve()
        self.addCleanup(shutil.rmtree, self.root)
        home = self.root / "home"
        self.env = {
            **os.environ,
            "HOME": str(home),
            "XDG_CONFIG_HOME": str(self.root / "config"),
            "JJ_USER": "Test User",
            "JJ_EMAIL": "test@example.com",
        }
        # The current repository, registered as proj, and another one.
        self.repo = home / "proj"
        self.other = home / "other"
        for repository, worktrees in ((self.repo, ("a1", "a2")), (self.other, ("b1",))):
            repository.mkdir(parents=True)
            _ = subprocess.run(
                ["jj", "git", "init"],
                cwd=repository,
                env=self.env,
                check=True,
                capture_output=True,
            )
            for name in worktrees:
                folder = home / ".worktrees" / repository.name / name
                folder.parent.mkdir(parents=True, exist_ok=True)
                _ = subprocess.run(
                    ["jj", "workspace", "add", "--name", name, str(folder)],
                    cwd=repository,
                    env=self.env,
                    check=True,
                    capture_output=True,
                )
        registry = self.root / "config" / "worktrees" / "repositories.json"
        registry.parent.mkdir(parents=True)
        _ = registry.write_text(
            json.dumps(
                {
                    "repositories": {
                        "proj": {"path": "~/proj"},
                        "other": {"path": "~/other"},
                    }
                }
            )
        )

    def candidates(
        self, shell: str, commandline: str, *, cwd: Path | None = None
    ) -> set[str]:
        """Return what SHELL offers to complete COMMANDLINE's last word.

        Descriptions are left out.
        """
        return set(self.described_candidates(shell, commandline, cwd=cwd))

    def described_candidates(
        self, shell: str, commandline: str, *, cwd: Path | None = None
    ) -> dict[str, str]:
        """Return what SHELL offers to complete COMMANDLINE's last word.

        Each candidate is mapped to its description.
        """
        if shell == "fish":
            return self.fish_candidates(commandline, cwd=cwd)
        return self.zsh_candidates(commandline, cwd=cwd)

    def fish_candidates(
        self, commandline: str, *, cwd: Path | None = None
    ) -> dict[str, str]:
        result = subprocess.run(
            [
                "fish",
                "--no-config",
                "-c",
                "set -g fish_complete_path; source $argv[1]; complete -C $argv[2]",
                str(installed_completion("fish/vendor_completions.d/worktrees.fish")),
                commandline,
            ],
            cwd=cwd if cwd is not None else self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        )
        lines = (
            line.partition("\t") for line in result.stdout.splitlines() if line != ""
        )
        return {value: description for value, _, description in lines}

    def zsh_candidates(
        self, commandline: str, *, cwd: Path | None = None
    ) -> dict[str, str]:
        """Source the zsh completion and run it on COMMANDLINE as zle would.

        The run prints what the completion hands _describe that zsh would
        match against the typed word, as compadd does: the entries starting
        with PREFIX. _describe receives VALUE:DESCRIPTION entries whose colons
        in either part are escaped.

        As in zle, BUFFER and CURSOR hold the whole line, while words, CURRENT,
        and PREFIX cover only the command being completed: the words after the
        line's last command separator, ending in an empty word after a space.
        """
        script = """
            function compdef { :; }
            function _describe {
                local entry
                for entry in ${(P)2}; do
                    if [[ ${entry[1,${#PREFIX}]} == "$PREFIX" ]]; then
                        print -r -- $entry
                    fi
                done
            }
            BUFFER=$2
            CURSOR=${#BUFFER}
            words=(${(z)BUFFER})
            for ((i = ${#words}; i > 0; i--)); do
                if [[ ${words[i]} == (';'|'&&'|'||'|'|') ]]; then
                    words=(${words[i+1,-1]})
                    break
                fi
            done
            if [[ $BUFFER == *' ' ]]; then
                words+=('')
            fi
            CURRENT=${#words}
            PREFIX=${words[CURRENT]}
            source $1
            _worktrees
        """
        result = subprocess.run(
            [
                "zsh",
                "-f",
                "-c",
                script,
                "completion-test",
                str(installed_completion("zsh/site-functions/_worktrees")),
                commandline,
            ],
            cwd=cwd if cwd is not None else self.repo,
            env=self.env,
            check=True,
            capture_output=True,
            text=True,
        )
        completions: dict[str, str] = {}
        for line in result.stdout.splitlines():
            if line != "":
                value, description = re.split(r"(?<!\\):", line, maxsplit=1)
                # zsh's _describe drops the backslashes from both parts.
                completions[re.sub(r"\\(.)", r"\1", value)] = re.sub(
                    r"\\(.)", r"\1", description
                )
        return completions

    def test_completes_subcommands(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "worktrees "),
                    {
                        "new",
                        "open",
                        "rename",
                        "list",
                        "reset",
                        "close",
                        "remove",
                        "repo",
                        "help",
                    },
                )

    def test_completes_the_command_after_a_separator(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "true; worktrees open "),
                    {"a1", "a2", "proj/a1", "proj/a2", "other/b1"},
                )
                self.assertEqual(
                    self.candidates(shell, "true && worktrees repo remove pr"), {"proj"}
                )

    def test_completes_bare_names_and_labels_inside_a_repository(self) -> None:
        expected = {"a1", "a2", "proj/a1", "proj/a2", "other/b1"}

        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(self.candidates(shell, "worktrees open "), expected)
                self.assertEqual(self.candidates(shell, "worktrees rename "), expected)
                self.assertEqual(
                    self.candidates(shell, "worktrees reset --dry-run "), expected
                )
                self.assertEqual(self.candidates(shell, "worktrees close "), expected)
                self.assertEqual(self.candidates(shell, "worktrees remove "), expected)

    def test_completes_worktrees_after_an_app(self) -> None:
        expected = {"a1", "a2", "proj/a1", "proj/a2", "other/b1"}

        for shell in SHELLS:
            for command in ("open", "close"):
                with self.subTest(shell=shell, command=command):
                    self.assertEqual(
                        self.candidates(shell, f"worktrees {command} --app rex "),
                        expected,
                    )
                    self.assertEqual(
                        self.candidates(
                            shell, f"worktrees {command} --app rex --app rex "
                        ),
                        expected,
                    )
                    self.assertEqual(
                        self.candidates(shell, f"worktrees {command} --app=rex "),
                        expected,
                    )
                    self.assertNotIn(
                        "a2",
                        self.candidates(shell, f"worktrees {command} --app rex a1 "),
                    )

    def test_completes_only_labels_outside_a_repository(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "worktrees open ", cwd=self.root),
                    {"proj/a1", "proj/a2", "other/b1"},
                )

    def test_stops_completing_worktrees_once_one_is_given(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertNotIn("a2", self.candidates(shell, "worktrees open a1 "))
                # NEW is the user's own name, so rename offers nothing for it.
                self.assertEqual(self.candidates(shell, "worktrees rename a1 "), set())
                self.assertNotIn("a2", self.candidates(shell, "worktrees reset a1 "))
                self.assertNotIn("a2", self.candidates(shell, "worktrees close a1 "))
                self.assertNotIn("a2", self.candidates(shell, "worktrees remove a1 "))

    def test_completes_each_subcommands_options(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertIn("--base", self.candidates(shell, "worktrees new --"))
                self.assertNotIn("--app", self.candidates(shell, "worktrees new --"))
                for command in ("open", "close"):
                    self.assertIn(
                        "--app", self.candidates(shell, f"worktrees {command} --")
                    )
                    self.assertEqual(
                        self.candidates(shell, f"worktrees {command} --app "),
                        {"rex", "herdr"},
                    )
                self.assertTrue(
                    {"--json", "--names"} <= self.candidates(shell, "worktrees list --")
                )
                self.assertNotIn(
                    "--names", self.candidates(shell, "worktrees list --json --")
                )
                self.assertIn("--dry-run", self.candidates(shell, "worktrees reset --"))
                self.assertIn("--dry-run", self.candidates(shell, "worktrees close --"))
                self.assertIn(
                    "--dry-run", self.candidates(shell, "worktrees remove --")
                )
                self.assertNotIn(
                    "--json", self.candidates(shell, "worktrees repo list --")
                )
                self.assertIn(
                    "--names", self.candidates(shell, "worktrees repo list --")
                )
                self.assertNotIn(
                    "--dry-run", self.candidates(shell, "worktrees repo remove --")
                )
                self.assertIn("--name", self.candidates(shell, "worktrees repo add --"))
                self.assertNotIn(
                    "--name", self.candidates(shell, "worktrees repo remove --")
                )
                self.assertIn(
                    "--dry-run", self.candidates(shell, "worktrees repo migrate --")
                )

    def test_offers_options_only_after_a_dash(self) -> None:
        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertNotIn(
                    "--dry-run", self.candidates(shell, "worktrees reset ")
                )
                self.assertNotIn("--help", self.candidates(shell, "worktrees "))

    def test_completes_repo_commands_and_registered_repositories(self) -> None:
        for name in ("folder", ".hidden"):
            (self.root / name).mkdir()

        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.candidates(shell, "worktrees repo "),
                    {"add", "rename", "remove", "list", "migrate"},
                )
                for command in ("rename", "remove"):
                    self.assertEqual(
                        self.candidates(shell, f"worktrees repo {command} "),
                        {"proj", "other"},
                    )
                    self.assertEqual(
                        self.candidates(shell, f"worktrees repo {command} proj "), set()
                    )
                self.assertNotIn("a1", self.candidates(shell, "worktrees repo add "))
                # NAME is the user's own; the folder completes after it.
                self.assertEqual(
                    self.candidates(shell, "worktrees repo add --name "), set()
                )
                self.assertIn(
                    "folder/",
                    self.candidates(
                        shell, "worktrees repo add --name x ", cwd=self.root
                    ),
                )
                # As in fish's and default zsh's directory completion, hidden
                # folders appear only once the typed name starts with a dot,
                # and candidates come sorted (zsh's stub tells _describe not to
                # sort).
                self.assertEqual(
                    list(
                        self.described_candidates(
                            shell, "worktrees repo add ", cwd=self.root
                        )
                    ),
                    ["config/", "folder/", "home/"],
                )
                self.assertEqual(
                    self.candidates(shell, "worktrees repo add .h", cwd=self.root),
                    {".hidden/"},
                )
                # The typed ~ stays, as in the shell's own directory completion.
                self.assertEqual(
                    self.candidates(shell, "worktrees repo add ~/pr", cwd=self.root),
                    {"~/proj/"},
                )

    def test_completes_base_revisions_and_bookmarks(self) -> None:
        for command in (
            ["jj", "git", "init", "."],
            ["jj", "bookmark", "create", "stack-me", "-r", "@"],
        ):
            _ = subprocess.run(
                command, cwd=self.root, env=self.env, check=True, capture_output=True
            )

        for shell in SHELLS:
            with self.subTest(shell=shell):
                candidates = self.candidates(
                    shell, "worktrees new a3 --base ", cwd=self.root
                )

                self.assertTrue({"trunk()", "@", "@-", "stack-me"} <= candidates)

    def test_describes_values_with_their_arguments_help(self) -> None:
        _ = subprocess.run(
            ["jj", "bookmark", "create", "stack-me", "-r", "@"],
            cwd=self.repo,
            env=self.env,
            check=True,
            capture_output=True,
        )
        worktree_help = "NAME in the current repository, or REPO/NAME as worktrees list shows it; omit to pick with fzf"

        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(
                    self.described_candidates(shell, "worktrees open proj/a")[
                        "proj/a1"
                    ],
                    worktree_help,
                )
                self.assertEqual(
                    self.described_candidates(shell, "worktrees rename proj/a")[
                        "proj/a1"
                    ],
                    worktree_help,
                )
                self.assertEqual(
                    self.described_candidates(shell, "worktrees repo rename pr")[
                        "proj"
                    ],
                    "the repository's registered name, as worktrees repo list --names prints it",
                )
                self.assertEqual(
                    self.described_candidates(
                        shell, "worktrees repo add ~/pr", cwd=self.root
                    )["~/proj/"],
                    "its main checkout, one of its worktrees, or a folder inside either (default: the current directory)",
                )
                revisions = self.described_candidates(shell, "worktrees new a3 --base ")
                self.assertEqual(
                    revisions["stack-me"], "revision to start on (default: trunk())"
                )
                # The fixed revisions keep labels of their own.
                self.assertEqual(revisions["trunk()"], "Trunk")

    def test_completes_nothing_while_the_registry_is_unreadable(self) -> None:
        _ = (self.root / "config" / "worktrees" / "repositories.json").write_text(
            "not json"
        )

        for shell in SHELLS:
            with self.subTest(shell=shell):
                self.assertEqual(self.candidates(shell, "worktrees open "), set())
                self.assertEqual(
                    self.candidates(shell, "worktrees repo remove "), set()
                )


if __name__ == "__main__":
    _ = unittest.main()
