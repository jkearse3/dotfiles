# diff-review-eval

Compares versions of the `diff-review` skill's reviewer on a fixed set of review
targets whose bugs are known, so a change to the skill comes with evidence that
it catches more real defects without adding noise. This README explains how the
evaluation works.

## What it measures

Each version of the skill reviews the same cases. Blind judges then decide, for
every review, which known bugs it found and whether its other findings are real.
The totals answer two questions:

- **Recall:** how many known bugs each version reports, overall and of High or
  Critical severity.
- **Noise:** how many of its findings are wrong, misstated, or bait a correct
  review leaves out.

Totals compare only versions run together: models, cases, and judges change
between runs, so a number from an earlier run is context, not a baseline.

## Terms

- **Case:** one review target. A **fixture** case is a small synthetic jj
  repository built from data in this package; a **PR** case is a public pull
  request from the [Martian Code Review Bench][martian], fetched by commit.
- **Known bug** (`G1`, `G2`, …): a defect the case is known to hold. For PR
  cases these are the benchmark's golden comments; for fixtures, the defect the
  fixture plants.
- **Bait** (`B1`, …): something a correct review leaves out, such as a style
  rule nothing enforces or a deliberate design choice. Only fixtures carry bait.
- **Variant:** one version of the `diff-review` skill directory under a name you
  choose.
- **Label:** the random uppercase letter a variant gets in a run. Reviewers and
  judges see only labels, so judges cannot favor a version by its name.
- **Tier:** the set of cases a run uses, `quick` or `full`, unless `init --case`
  limits it to some of them.
- **Run:** one directory holding every variant's reviews of every case of a
  tier, or of those `init --case` names, and their judgments.

## What is under test

The reviewer's files: `references/reviewer.md`, `references/findings.md`, and
what they load. The briefs stand in for `SKILL.md`'s dispatch, giving the
reviewer the same boundary sentences and inputs it would, so a change to
`SKILL.md` itself, such as how it dispatches or reports, is not measured here
and needs testing by hand. The flake check `diff-review-eval-boundary` fails if
`SKILL.md`'s boundary sentences drift from the briefs' copy in
`src/diff_review_eval/data/reviewer-boundary.txt`.

## Commands

```sh
nix run .#diff-review-eval -- init "$TMPDIR/eval-run" --tier quick \
  --variant before="$TMPDIR/diff-review-before" \
  --variant after=modules/home/agents/skills/diff-review
```

`init RUN_DIR --tier quick|full --variant NAME=SKILL_DIR [--variant ...] [--case ID ...] [--cache DIR]`
prepares a run of the tier's cases, or only those `--case` names:

1. It refuses, with exit status 2, a `RUN_DIR` that exists or lies inside a Git
   or jj working copy, a `NAME` other than lowercase letters, digits, and
   hyphens, a repeated name, a `SKILL_DIR` without `references/reviewer.md` and
   `references/findings.md`, fewer than 1 or more than 26 variants, and two
   variants whose directories are identical, and a `--case` ID the tier lacks.
2. It fetches each PR case's merge base and head into the cache (see below).
3. In a temporary directory beside `RUN_DIR`, it copies each variant's skill
   directory, so editing the source afterwards changes nothing, and records a
   SHA-256 over the copy's relative paths and contents. The copy is writable by
   its owner, so a run directory made from a read-only skill, such as one in the
   Nix store, can be deleted. It builds each fixture once and copies it per
   variant, and writes one reviewer brief per variant and case. Then it renames
   the directory to `RUN_DIR`.
4. It checks out each PR case once per variant as a detached Git worktree of its
   cached clone, and lists every case repository in `targets.json`.

If any step fails, `init` removes what it made of `RUN_DIR`, naming on stderr
any path it could not remove. `init` prints the brief count and the path of
`run.json`. It starts no agent: the caller dispatches one fresh reviewer per
brief.

### The PR cache

PR clones live in `--cache DIR`, by default `$XDG_CACHE_HOME/diff-review-eval`
(`~/.cache/diff-review-eval` when unset or relative), one bare clone per
project, shared by runs and locked so concurrent runs wait. A clone holds only
the commits PR cases need, each with its full tree and blobs and none of its
history, and has no remote, so a request for any other object fails instead of
fetching. Fetches use HTTPS from `https://github.com` with the user's Git
configuration disabled, so no SSH rewrite, credential helper, or key prompt
applies. Each run's worktrees are registered in the clone; `init` prunes entries
whose directories are gone. Delete the cache to reclaim its space; the next run
fetches again.

`$DIFF_REVIEW_EVAL_GITHUB_URL` replaces `https://github.com` as the place
`owner/project.git` is fetched from. The tests point it at local repositories.

## Run directory

```text
RUN_DIR/
  run.json            tier, package revision, variants, and briefs
  jj-config.toml      the configuration jj builds and reads fixtures with
  targets.json        every case repository's files, HEAD, and jj @ after init
  variants/<label>/   each variant's skill copy
  repos/<label>/<case>/  each variant's own copy of each case
  briefs/<label>/<case>.md    reviewer briefs
  results/<label>/<case>.md   where each reviewer writes its Return
```

`run.json` records each variant's name, label, source path, and content hash,
and each brief's label, case, brief path, and result path.

## Cases and tiers

| Tier    | Fixtures                                    | PR cases                                                                       |
| ------- | ------------------------------------------- | ------------------------------------------------------------------------------ |
| `quick` | `f01`, `c1`, `c2`, `c3`                     | sentry-greptile 5, cal.com 10967, keycloak 36880, discourse-graphite 4         |
| `full`  | `f01`–`f10`, `c1`, `c1b`, `c2`, `c2f`, `c3` | the quick four plus sentry-greptile 1, grafana 79265 and 106778, cal.com 11059 |

- `f01`–`f10` each plant one defect of a kind reviews tend to miss, such as a
  guard on one path missing from its siblings or a test that passes with the bug
  present.
- `c1`, `c1b`, `c2`, and `c3` are controls: they carry bait, and `c1` and `c2`
  also minor or real defects, so they measure noise.
- `c2f` is `c2` after a fix squashed into its target, reviewed as a follow-up of
  the original target commit with the earlier review's findings. The fix
  resolves one finding and plants a new bug.
- The PR cases are the 8 pull requests from the benchmark the earlier evaluation
  used, 45 known bugs, 25 of them High or Critical. The quick four are those
  where earlier reviewers dropped the most known bugs, including the largest PR,
  sentry-greptile 5.

Fixtures alone missed what real PRs showed, and real PRs cannot plant the noise
traps the controls do, so each tier holds both.

## Cost

Measured subagent token use per reviewer: 90k–240k for a PR case (median about
150k; sentry-greptile 5 is the largest) and 54k–65k for a fixture case. Judge
costs are extrapolated from the earlier evaluation's judges, which scored by
text alone or read code for one or two PRs: about 100k–150k per PR judge and
80k–120k per fixture group with two variants.

| Tier    | Reviews per variant | Two variants, reviewers and judges | Each further variant |
| ------- | ------------------- | ---------------------------------- | -------------------- |
| `quick` | 8                   | about 2.3M tokens                  | about 0.85M          |
| `full`  | 23                  | about 5.6M tokens                  | about 2.1M           |

The full tier's PR checkouts take about 1.1 GB of disk per variant.

## What briefs require of reviewers

Every brief carries, verbatim, the two boundary sentences `SKILL.md`'s Delegate
step gives the reviewer, and adds rules that keep each review inside its case:

- Read only its repository and its variant's skill copy, and write only its
  result file. Otherwise a reviewer can stumble on the answer key, such as this
  package's case data.
- Use no network and invoke no skill, so every variant sees the same inputs and
  nothing leaves the machine.
- In a PR repository, run no `jj` or `jjx` command, read with `git` only, run no
  build, install, or test command, and run Python only as `python3 -I -B` from
  outside the repository: the code is untrusted, and `jj` would add a `.jj`
  directory to the checkout.
- In a fixture, run tests or Python only through `python3 -B`, so no
  `__pycache__` changes the repository. The flag is used rather than
  `PYTHONDONTWRITEBYTECODE`, which `-I` makes Python ignore.

A review that changes its repository anyway is detected from `targets.json`.

## Adding a case

Cases are listed in `src/diff_review_eval/data/cases.json`, which one parser,
`diff_review_eval.cases.parse_catalog`, validates: it rejects a missing field,
an unknown tier or severity, and a duplicate case, known bug, or bait ID.

- **Fixture:** add the repository's files to a module under
  `src/diff_review_eval/fixtures/` as a `FixtureSource` (base files, the files
  the target revision adds or rewrites, and its description), with a leading
  comment naming what it plants, and register it in `fixtures/__init__.py`. Then
  add its entry to `cases.json` with `kind` `fixture`, its tiers, its known bugs
  (`id`, `severity`, `description`), and its bait (`id`, `description`).
- **PR:** add an entry with `kind` `pr`, its `repository` (`owner/name`),
  `number`, `merge_base` and `head` commits, `title`, `body`, tiers, and known
  bugs, each with the benchmark's `severity`, `category`, and comment as its
  `description`, in the benchmark's order. Its ID is the repository name after
  the slash, a dash, and the PR number.

A new case changes the totals, so runs before and after it are not comparable.

## Benchmark data

The PR cases' known bugs come from [Martian Code Review Bench][martian],
`offline/golden_comments/*.json` at commit
`23a35d0d64f7de5a68e5679da08414e0edacea9b`, under its MIT license, whose text
ships beside the data as `src/diff_review_eval/data/martian-LICENSE`.

[martian]: https://github.com/withmartian/code-review-benchmark
