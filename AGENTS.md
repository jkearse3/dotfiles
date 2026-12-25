# Rules

## Nix

Run every command from the repository root.

- Evaluate all blueprints: `nix build --no-link .#eval-blueprints`
- Build: `nix run .#build-home` (`nix run .#build-system` for nix-darwin)
- Activate: `nix run .#switch-home` (only from the main checkout; in a linked
  worktree or secondary jj workspace it refuses, and `--allow-worktree`
  overrides this only when the user asks to activate that checkout)
- Update dependencies: `nix run .#flake-update`, following the `flake-update`
  skill (`packages/dotfiles-apps/skills/flake-update`), which covers fixing and
  explaining what an update breaks
- Measure agent rule tokens: `nix run .#rules-tokens -- --base <rev>` (per-rule
  counts of the rendered rules file, working tree against `<rev>`; omit `--base`
  for current counts only)
- Print the rendered agent rules: `nix run .#rules-print`
- Compare what every blueprint installs with a revision:
  `nix run .#blueprint-diff -- --base <rev>` (compares the built files, bin/,
  and activation scripts, package versions, and Homebrew packages; exits 0 when
  none differs, 1 when one does; run it after a refactor that should change
  nothing)
- Format: `nix fmt` (all file types via treefmt)
- Check (standalone tests, formatting, and lint): `nix flake check`
- Lint: `nix build --no-link .#lint` (builds only the lint flake checks and pi
  extension checks: Nix via statix/deadnix, tracked `.sh` and `.bash` files via
  shellcheck, tracked Go files via golangci-lint, and tracked Python files via
  Pyrefly (`all` preset) and Ruff's default rules plus a limit of 88 columns on
  docstring and standalone comment lines, and files under `features/` via the
  ast-grep rules in `flake/lint/features`)

Routine commands select the blueprint from
`$XDG_CONFIG_HOME/dotfiles/blueprint-id`, defaulting the config root to
`~/.config`; do not pass `--blueprint` when that marker exists. If a
blueprint-dependent command reports that no blueprint is selected, run
`nix eval .#blueprints --apply builtins.attrNames` to discover the configured
blueprint IDs, ask the user which blueprint to apply to this device, then
bootstrap with `nix run .#switch-home -- --blueprint <blueprint-id>`. Home
Manager creates the marker, so subsequent commands do not need `--blueprint`.
Never infer the blueprint from the hostname, username, or hardware.

The `nix` on `PATH` is a wrapper that runs `jj util snapshot` first, because Nix
reads this flake through Git and sees a new file only after a snapshot. If a
command misses a new file because the wrapper is not installed yet, run
`jj status` and retry. When the snapshot fails, for example because the Mac does
not have its Secure Enclave git key yet (`bootstrap/secure-enclave-keys.sh`),
`nix` stops; set `NIX_SKIP_JJ_SNAPSHOT=1` only when evaluating without new files
is acceptable.

To build against a local checkout of the `dotfiles-private` input, set
`DOTFILES_PRIVATE_LOCAL` for the `nix run .#…` apps (`1`, `true`, or `yes` for
`~/dotfiles-private`, or a checkout path); plain `nix` commands need
`--override-input dotfiles-private path:<checkout>` instead.

## Features

`features/` holds features; see `docs/architecture.md`.

- A feature is `features/<name>/`, listed in `flake/features.nix`; its
  `default.nix` is a manifest naming its module files and `requires`, such as
  `{ requires = [ "homebrew" ]; homeManager = ./home-manager.nix; darwin = ./darwin.nix; }`.
- `home-manager.nix` is an ordinary Home Manager module and `darwin.nix` an
  ordinary nix-darwin module; split either into part files it imports.
- Register a feature's own checks in `checks.nix`, named in the manifest as
  `checks = ./checks.nix`; they run as `<feature>-<check>`.
- Declare in `requires` every feature whose options a feature's modules read or
  set, or whose installed tools it relies on.
- The `feature-<name>` check evaluates each feature with only those and names a
  missing feature whose options it reads or sets; it cannot see tool reliance.
- Declare a feature's options only under its own name, such as `ssh.keyHandles`;
  the `feature-<name>` check fails on any other new top-level name.
- Put a Mac app's Homebrew cask in the feature that configures it, which then
  requires `homebrew`; `apps` holds casks no feature configures.
- A blueprint applies a feature by listing `<name>` in `features`.
- A feature reads only files in its own directory, written as literal relative
  paths; it takes packages from `pkgs` (`overlays/packages.nix`) and other flake
  values from the `dotfiles.*` options in `flake/blueprints/flake-values.nix`.

## Completions

Every argparse program a package in `packages/` installs ships fish and zsh
completions generated at build time by `argparse-completions`. Scripts run only
as activation helpers are exempt.

Each such program is a standard Python project, which `argparse-completions`
reads:

1. Declare each command in `pyproject.toml` under `[project.scripts]`, keep the
   code under `src/`, and build it with `buildPythonApplication`.
2. In the module each script's entry point names, add a `completion_parser()`
   function that returns a fresh parser from the same function the program
   parses with, and attach `complete_with` sources to arguments whose values the
   shell cannot guess. Import `argparse_completions` only inside that function,
   so the program never loads it when it runs.
3. In its `package.nix`, add `argparse-completions` and `installShellFiles` to
   `nativeBuildInputs`, and in `postInstall` run
   `argparse-completions --out completions` and install each script's pair with
   `installShellCompletion`. Never check the generated scripts in.
4. Test the completions in real fish and zsh with
   `argparse_completions.testing`, in a `test_completion.py` under `tests/`.

`packages/jjx` does all four.

## Go CLIs

The repository is one Go module. A Go CLI is a main package in
`packages/<name>/`, beside a `package.nix` that calls `mkGoCli` with that name.
`packages/worktree-include` is the example to follow.

1. After changing what Go code imports, run `packages/go-modules/update.sh`,
   which tidies the root `go.mod` and `go.sum` and pins their Nix hash;
   evaluation fails until they agree.
2. Keep a CLI's code inside its folder; Go packages in its own `internal/` are
   closed to the other CLIs. Once a second CLI needs some of it, make that code
   a package of its own, `packages/go-<name>/`, whose `package.nix` calls
   `mkGoLibrary`, and name it in the `goLibraries` of each CLI that imports it,
   or in the `checkLibraries` of one that only imports it in tests.
3. Run the Cobra command with `cli.Main` of `packages/go-cli`, which `mkGoCli`
   gives every CLI. It exits 2 for a command line the program does not accept
   and 1 for any other failure, unless the command returns its error with
   `cli.WithStatus`, and prints the completion scripts `mkGoCli` installs. Give
   an argument or option value its candidates in a completion function; without
   one it completes to nothing.
4. Read arguments and the current directory, and print, only in the command. The
   functions it calls take what they need as parameters and return results.
5. Run Git with `packages/go-git`, which puts a pinned Git on PATH and ignores
   the repository a calling Git hook exports, and jj with `packages/go-jj`. Pass
   `pinRuntimeInputs = false` to `mkGoCli` for a CLI that must run the user's.
6. Write every test in Go, beside the code it tests, as the first of these that
   can show the behavior:
   - call the function, in a table when many inputs take the same steps;
   - call the function against the real Git, jj, or direnv in a temporary
     repository, which `packages/go-git/gittest` or `packages/go-jj/jjtest`
     creates;
   - run a command line in the test's process with `Run` of
     `packages/go-cli/clitest`, or complete one with `Complete`;
   - run the program where another one starts it, such as Git a hook:
     `clitest.Install` provides the one `TestMain` names with `clitest.RunAs`.

   `installCheck` is only for what the finished package adds, such as a pinned
   program. `go-cli` alone tests completion in real fish and zsh.

## Workflow Tooling

This repository defines the user's agent workflow and the tools it runs on. The
workflow must stay composable and able to evolve piece by piece, so that losing
or replacing one tool never takes a large part of the workflow with it. When
proposing, adopting, or wiring a tool into it:

- Keep workflow state in open, plain formats readable without the tool, such as
  Markdown, Mermaid, JSON, or files in the repository.
- Depend on a tool only through a narrow seam, such as one command name or a
  documented format, so that replacing the tool changes only the seam's
  implementation.
- Make each tool optional to the flow: when it fails or is removed, the flow
  falls back to a less convenient path instead of stopping.
- Prefer small single-purpose tools over platforms that bundle storage,
  integrations, and UI, and state the lock-in cost when proposing one that does.
- Pin every tool in Nix through this flake, so the same lock always yields the
  same tool. A prebuilt upstream release fetched by hash qualifies; an install
  script, a global package manager, or anything fetched unpinned does not.

## Agent Rules

Write each shared rule in `features/agents/rules/` as a terse bullet list, one
idea per bullet, no paragraphs. Rules may name skills; skills never name rules.
Check the result with `nix run .#rules-print` and its cost with
`nix run .#rules-tokens`.
