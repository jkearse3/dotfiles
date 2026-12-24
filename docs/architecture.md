# Architecture

The repository composes configuration in one direction:

```text
packages -> features -> blueprints -> flake outputs
```

## Layers

`packages/` contains derivation implementations. `overlays/packages.nix`
registers those derivations as the `pkgs.repo` set, and `flake/packages.nix`
exports that set as the flake's packages. `flake/nixpkgs.nix` constructs the one
package set, from `nixpkgs-unstable`, that the flake's own builds use:
repository packages, apps, checks, formatters, development shells, and
configurations. Packages taken from the `llm-agents` input, such as the coding
agents the home configuration installs, keep that flake's own nixpkgs pin.

The repository is one Go module, whose `go.mod` is at the root, so its Go CLIs
share dependency versions and one Nix download of them, the `go-modules`
package. `packages/go-modules/update.sh` refreshes the dependencies and the hash
that pins the download; evaluation fails naming it when `go.mod` or `go.sum`
changed without it.

`lib/` contains Nix functions that build packages. `lib/mk-go-library.nix`
builds and tests a Go package that other packages here import. A package names
the ones it imports in `goLibraries`, or in `checkLibraries` when only its tests
do, so a change to one rebuilds only the packages that use it.
`lib/mk-go-cli.nix` builds a Go CLI on top of that. Every CLI runs its command
with one such package, `go-cli`, which also prints the completion scripts the
build installs.

`overlays/` contains nixpkgs overlays: `overlays/packages.nix` adds the package
sets described under [Module Interfaces](#module-interfaces), and the others
patch or override upstream packages. `flake/nixpkgs.nix` applies them to that
package set.

`features/` holds every Home Manager and nix-darwin module, grouped into
features. Features use the package and value interfaces the flake layer
supplies; they do not inspect flake inputs, blueprint IDs, or blueprint
declarations. A feature is a directory `features/<name>/` whose `default.nix` is
a manifest: the features it `requires` and which of its two module files it has,
such as
`{ requires = [ "homebrew" ]; homeManager = ./home-manager.nix; darwin = ./darwin.nix; }`.
`home-manager.nix` is an ordinary Home Manager module and `darwin.nix` an
ordinary nix-darwin module, each importing any part files it is split into; a
concern whose halves share a value, such as shell's runtime directory, keeps
both modules in one part file around one `let`, and each half imports its module
from there. A tool's configuration and its Homebrew cask therefore live in one
directory, beside the files they read, such as `init.lua`; a feature with a cask
requires `homebrew`, which enables Homebrew, and `apps` holds the casks no other
feature configures. `flake/features.nix` lists every feature by name and imports
`features/<name>`, so the name and the path cannot disagree, and nothing in
`features/` takes effect unless something imports it. It checks every manifest's
shape and declares the features as the typed option `dotfiles.features`. An
unknown key, a half that is not exactly `./home-manager.nix` or `./darwin.nix`,
a module file the manifest does not name, a requirement naming no feature, and a
directory under `features/` missing from the list each fail evaluation with a
message naming the file and the fix. A blueprint applies a feature by listing
its name in `features`; selecting one without a feature it requires fails,
naming the blueprint, the feature, and what to add. The generated
`feature-<name>` checks keep the option dependencies in `requires` accurate:
each evaluates one feature's configurations with only the features it requires,
every other feature's option namespace replaced by a stand-in that fails naming
the requirement to add when the feature reads or sets it, and any other thrown
error preceded by a trace saying which feature was checked; an error Nix cannot
catch, such as a missing attribute, fails without the trace. A feature's
reliance on another's installed tools, such as a command its configuration runs
from the home profile, is invisible to the check and declared in `requires` by
hand. The stand-ins work because a feature declares options only under its own
name; the same check fails, naming the feature, when one adds any other
top-level option name. A feature reads only files in its own directory, so it
reaches another feature only through `requires` and that feature's options. The
`lint-features` check enforces this: an ast-grep rule in `flake/lint/features`
finds every path literal that goes up a directory, and `check-parent-paths.sh`
fails each one that resolves outside the feature, saying what to use instead;
one that stays inside, such as `../skills.nix` from a subdirectory, is allowed.
Nix itself refuses absolute paths in flake evaluation, and features receive no
`self`. A path built from strings, such as `./sub + "/../x"`, still gets
through; that takes intent, and review sees it. A feature's modules take
packages from `pkgs` and other flake values from the `dotfiles.*` options
described under Module Interfaces.

`blueprints/default.nix` contains complete reusable configuration recipes. A
blueprint selects features by name for a typed platform, user identity, and
state versions, and may add a Home Manager or nix-darwin module of its own,
which today only sets the VCS identity policy. The workstation's feature list is
local to this file, and both blueprints reuse it. The blueprints form the
laptop-dev family: `laptop-dev-default` is the development workstation for any
machine without work-specific tweaks, and `laptop-dev-work` is the same
workstation with them. No blueprint configures a secret provider, because
secrets resolve through machine-local SecretSpec state (see
[Secrets](secrets.md)). The work blueprint composes local private profile data
into repository-scoped Git and Jujutsu identities while retaining the shared
personal identity as its default.

`flake/` contains flake-parts integration. Of the repository's own files,
`flake.nix` imports modules from `flake/`, each explicitly; the `flake/` modules
wire in `packages/`, `overlays/`, `features/`, and `blueprints/`, and blueprints
select features by name. Outside `flake/`, no directory holds flake-parts
modules: `packages/`, `lib/`, `overlays/`, and `blueprints/` hold plain
functions that their `flake/` module calls or passes on, and `features/` holds
plain data that `flake/features.nix` imports. `flake/nixpkgs.nix` supplies
shared per-system package arguments to the development shell and configuration
constructors. `flake/blueprints/default.nix` calls `blueprints/`, defines the
blueprint schema, validates blueprint IDs, derives output names, and exports the
selector inventory. Its private Home and Darwin constructors,
`home-configuration.nix` and `darwin-configuration.nix`, sit beside it. The
constructors select packages, inject identity and state versions, apply required
configuration baselines, and import the blueprint's own module and its features'
modules. Workstation policy belongs in features.

`flake/checks.nix` registers the standalone tests that `nix flake check` runs. A
test runs inside the derivation that delivers what it tests, such as a package
build or a module derivation the home configuration builds. A test that nothing
builds runs as an explicitly registered flake check instead. Repository packages
are also registered as checks, because the home build does not necessarily build
every package. A check that only runs a script with some tools is defined in
`flake/checks.nix`; a check that needs more lives in its own `check.nix` next to
its tests and is registered with `callPackage`, as `overlays/packages.nix`
registers `packages/*/package.nix`. A feature registers its own checks: its
manifest names `checks = ./checks.nix`, a function of `{ pkgs, dotfiles }`
returning checks by name, and `flake/features.nix` adds each as
`<feature>-<check>`, such as `neovim-lua-specs`. `flake/checks.nix` keeps the
checks that span features or need a blueprint's configuration, such as
`secret-wrappers` and `neovim-startup`.

Lint runs as flake checks too, so `nix flake check` gates it. `lint-nix`,
`lint-shell`, `lint-go`, and `lint-python` run statix and deadnix, shellcheck,
golangci-lint, and Pyrefly plus Ruff in the sandbox over the files in the flake
source; untracked files are not linted. The `lint` package depends on those
checks and `pi-extensions-checked`, so `nix build --no-link .#lint` is the fast
subset that builds only lint.

## Commands

Read-only work uses plain Nix commands from the repository root: `nix fmt`,
`nix flake check`, and `nix build` of the `lint` and `eval-blueprints` packages.
The imperative workflows are flake apps run with `nix run .#<app> -- [options]`,
described under [Blueprint Outputs](#blueprint-outputs). No repository script
adds flags to these commands, so the binary cache comes from the user's Nix
configuration (the Nix home module copies `nixConfig` from `flake.nix`), and a
plain command reads a local `dotfiles-private` checkout only when given
`--override-input dotfiles-private path:<checkout>`. The `nix` wrapper below
only snapshots the working copy; it passes arguments through unchanged.

## Working-Copy Snapshots

In a colocated jj repository, Nix reads a flake through Git and sees only the
files in the Git index, which jj updates when it snapshots the working copy, so
a file created since the last jj command is missing from a flake evaluation. The
home configuration therefore puts a `nix` wrapper (`packages/nix-jj-snapshot`)
ahead of the real Nix on `PATH`; it runs `jj util snapshot` in the current
directory's repository, then the real Nix with the same arguments. Run `nix`
from inside the repository whose flake it reads: a flake reference to another
checkout is not snapshotted.

Jujutsu signs every commit it writes, including working-copy snapshots, with the
Mac's Secure Enclave key, which needs no approval (see `docs/ssh.md`). When the
snapshot fails, for example on a Mac that does not have its key yet, the wrapper
stops before running Nix; `NIX_SKIP_JJ_SNAPSHOT=1` skips the snapshot. The
wrapper's script describes when it skips the snapshot on its own, and
`features/nix/jj-snapshot.nix` how it stays first on `PATH`. Where the wrapper
does not run, such as before the first Home Manager activation, `jj status`
snapshots by hand.

## Blueprint Outputs

The canonical `.#blueprints` inventory maps each blueprint ID to its platform,
user, Home output name, and Darwin output name. The flake apps use this
inventory for explicit `--blueprint` selection and for the managed
`dotfiles/blueprint-id` marker. A blueprint ID is configuration identity, not a
hostname or physical-device identity.

Home Manager and nix-darwin remain separate outputs. They can be evaluated,
built, and activated independently; no constructor embeds Home Manager into
nix-darwin. The `eval-blueprints` package records the derivation paths of every
blueprint's Home Manager and nix-darwin configuration without depending on them,
so `nix build --no-link .#eval-blueprints` evaluates every blueprint without
building one, and fails when any of them fails to evaluate.

The `build-home`, `switch-home`, `build-system`, and `switch-system` flake apps
(`flake/apps.nix`) build or activate one blueprint's configuration through nh,
for example `nix run .#build-home -- --blueprint <blueprint-id>`. They run the
`dotfiles-apps` script (`packages/dotfiles-apps`), which carries the inventory
from build time, selects the blueprint from `--blueprint` or the marker, and
adds the `DOTFILES_PRIVATE_LOCAL` override to its nh calls. `switch-home` and
`switch-system` also refuse to run from a linked Git worktree or secondary jj
workspace, naming the main checkout, because activation installs that checkout's
files for every session; `--allow-worktree` overrides this.

The same script backs the `package-update` and `flake-update` apps.
`package-update` runs every `packages/*/update.sh --latest` updater (`--dry-run`
prints the new pins without editing files). `flake-update`
(`packages/dotfiles-apps/flake-update.sh`) updates `flake.lock` and runs the
updaters in a jj change of its own, described `build(nix): update dependencies`.
When anything changed, it builds `eval-blueprints`, runs `nix flake check`, and
builds the Home Manager and nix-darwin configurations of the blueprint the
marker selects, then commits the change with jj and gives it a local bookmark,
so the update can be found and pushed. The bookmark is named
`flake-update-<YYYY-MM-DD>` after the local date, or, when a local or remote
bookmark already has that name, `flake-update-<YYYY-MM-DD>-2`, `-3`, and so on.
An update whose revision already has a local bookmark, such as one put on the
empty `@` it was built in, keeps that bookmark and gets no other. When
bookmarking fails, the run warns and still succeeds, since the update is
committed. Runs that end before the commit create no bookmark.

The commit description lists the flake inputs whose revisions moved, the package
pins and Go modules whose versions changed, and the package versions that differ
from the configurations built from the parent revision, across the whole
closures of what the blueprint installs, so packages behind unversioned wrappers
count too. Each line names only the versions a package lost and gained, packages
that moved together share a line, and the heading names the blueprint's Nix
system in place of the target-triple suffix some toolchain components carry.
`flake-update` formats and validates it with `commit-message`. Each phase of a
run starts with a `==>` line, and a successful run ends with
`==> Committed the dependency update as <change-id> (bookmark <name>)`.

When a check fails, `flake-update` exits 1 and leaves the update uncommitted in
`@`. Fix the failure there and run it again: seeing a non-empty `@` with the
update's subject, it reruns the checks without updating again and commits the
fix in the same change. An explanation of the fix written into the description
of `@` with `jj describe` stays above the generated lists. When `@` changes
files other than `flake.lock`, `go.mod`, `go.sum`, and the files of packages
with an updater, the run refuses to check or commit until that explanation
exists. `jj abandon @` discards the update instead. It also refuses to commit
when `@` changed while the checks ran. When `nix flake update` or an updater
fails, it restores `@` to its parent instead, so no partial update remains.

`nix flake update` runs without the `DOTFILES_PRIVATE_LOCAL` override, which it
would otherwise write into `flake.lock`; only the checks build against the local
checkout.

## Module Interfaces

Modules take packages from `pkgs`. Beside nixpkgs, `overlays/packages.nix` adds
one set per flake that builds packages outside nixpkgs, so a package's name says
where it comes from and no nixpkgs name changes meaning: `pkgs.repo` holds the
packages built from `packages/`, `pkgs.llm-agents` the llm-agents flake's coding
agents, and `pkgs.mermaid-ascii` that flake's packages. Evaluation fails when
nixpkgs itself defines one of these set names. The flake's `packages` output is
`pkgs.repo`, so the configurations install the same derivations it exports.

No module receives a special argument. The other flake values every Home Manager
and nix-darwin module of a blueprint may read are typed read-only options that
`flake/blueprints/flake-values.nix` declares and both builders import:
`dotfiles.nixConfig` is the `nixConfig` that `flake.nix` declares, which the Nix
module copies into the user's Nix configuration, and `dotfiles.repoFiles` holds
the repository files outside a module's directory that it may read, which
`flake/repo-files.nix` names.

A feature that contributes agent skills, such as `playwright-cli`, sets the
`agents.extraSkills` option and requires the `agents` feature, which declares
it. Agent frontends read sandbox wrappers from the `nono.mkWrapper` option of
the `nono` feature and secret-environment wrappers from the `secrets.mkWrapper`
option of the `secrets` feature; the `agents` feature requires both, so a
blueprint that selects it without either fails, naming the missing feature.
These dependencies do not rely on another aggregate import or import ordering.

A file outside `features/` that a feature reads, such as `secretspec.toml`,
reaches it through the `dotfiles.repoFiles` option, set from
`flake/repo-files.nix`, which names every such file.

`features/secrets` owns secret resolution mechanics: it runs each consumer's
command under SecretSpec against the committed, value-free `secretspec.toml`
registry. Consuming modules name a logical secret environment only, which maps
to a same-named SecretSpec scope. The concrete provider is machine-local state
mapped to the `dotfiles` alias, so neither a consumer nor a blueprint changes
when the provider does. See [Secrets](secrets.md) for the full boundary and
commissioning workflow.

## Home Migrations

A home migration rewrites user state that an older configuration or tool left
behind, such as a deprecated key in files the configuration does not own. It
lives beside the module whose state it migrates, as a `home.activation.migrate*`
step after `writeBoundary` that runs its command through `run`, so a dry run
only prints it. The command is safe to rerun on every switch: it changes only
files still in the old shape and prints one line per file it changes. A comment
on the step states when to delete it. The command's fixture test runs in the
derivation the activation step runs, which is also registered as a flake check.
Migrations keep no ledger of applied migrations and no order between them.

## Extension Rules

Add a package implementation under `packages/` and register it explicitly in the
`repo` set of `overlays/packages.nix`. Add a Nix function that builds several
packages under `lib/`. Add an override of an upstream package as an overlay
under `overlays/` and list it explicitly in `flake/nixpkgs.nix`. Add a
standalone test that no derivation builds by registering it explicitly in
`flake/checks.nix`; when the check needs more than running a script with some
tools, define it in a `check.nix` next to its tests and register that file
there. Add reusable policy to the feature it belongs to, or as a new feature.
Add a migration of user state as a [home migration](#home-migrations) in the
feature that owns that state. Add a blueprint as another typed declaration in
`blueprints/default.nix`. Add flake integration as a flake-parts module under
`flake/` and import it explicitly from `flake.nix`. Add a feature as a directory
`features/<name>/` whose `default.nix` manifest names its `home-manager.nix`,
`darwin.nix`, and `checks.nix`, whichever it has, list `<name>` in
`flake/features.nix`, and list it in a blueprint's `features`. Do not derive
blueprints from hostnames or discover features from the filesystem.
