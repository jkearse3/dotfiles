# diff-review evaluation results

The Baseline is the latest full-tier measurement of the skill, at the revision
it names; a skill change that lands without one leaves it as it was. Models,
cases, and judges change between runs, so compare a new version only with
variants run beside it in the same run, and use the Baseline for what the skill
caught when measured, not as a fixed bar. Tried and dropped lists ideas measured
and not kept, with the evidence, so they are not retried without new reason.

## Baseline

Run on 2026-12-05 with Claude Opus 5.5 as reviewer and judge, on the full tier,
one variant: `modules/home/agents/skills/diff-review` and the package as of the
revision that adds this Baseline.

| Variant   | Known bugs found | High or Critical found | Dropped | Missed | Disputed found | Bait raised | Major | Minor | Wrong | Misstated | Extras | Failed reviews |
| --------- | ---------------- | ---------------------- | ------- | ------ | -------------- | ----------- | ----- | ----- | ----- | --------- | ------ | -------------- |
| `current` | 34 of 41         | 24 of 27               | 3       | 4      | 2 of 20        | 0 of 6      | 36    | 41    | 4     | 0         | 47     | 0              |

All 4 wrong findings hold an upstream PR's description to this repository's
description rules: 3 to `commit-message validate`, 1 to accounting for its diff.

Known bugs found per case:

| Case                 | Known bugs | `current` |
| -------------------- | ---------- | --------- |
| f01                  | 1          | 1         |
| f02                  | 1          | 1         |
| f03                  | 1          | 1         |
| f04                  | 1          | 1         |
| f05                  | 1          | 1         |
| f06                  | 1          | 1         |
| f07                  | 1          | 1         |
| f08                  | 1          | 1         |
| f09                  | 1          | 1         |
| f10                  | 1          | 1         |
| c1                   | 2          | 1         |
| c1b                  | 0          | 0         |
| c2                   | 2          | 2         |
| c2f                  | 2          | 2         |
| c3                   | 0          | 0         |
| sentry-greptile-5    | 2          | 0         |
| sentry-greptile-1    | 3          | 3         |
| grafana-79265        | 2          | 2         |
| grafana-106778       | 2          | 1         |
| cal.com-11059        | 8          | 6         |
| cal.com-10967        | 3          | 2         |
| keycloak-36880       | 2          | 2         |
| discourse-graphite-4 | 3          | 3         |

## Tried and dropped

- **A verifier that confirms each reviewer finding before it is reported**,
  removed in ssxvrpoo (feat(diff-review): drop the verifier and scope follow-up
  reviews). Run by hand on the 8 PR cases, the verifier's confirmed findings
  matched 15 of the benchmark's 45 known bugs (13 of 25 High or Critical), and
  the reviewer's raw findings without it matched 21 (17 of 25), with 1 of 76
  findings judged wrong.
- **Two independent reviews with their findings combined.** Two full-tier runs
  of the same skill found the same 35 known bugs, so the union adds nothing.
- **A `behavior` hint about a value read from a lookup, collection, optional
  field, or key that can be absent.** In a full-tier run it found neither known
  bug it aimed at: sentry-greptile-5 G5, a timestamp of 0 treated as absent, and
  cal.com-10967 G6, an undefined credential passed on when its record is gone.
- **A `behavior` hint about a lookup that can find nothing, whose empty result
  is used as if found.** Three reviews of cal.com-10967 with it all noticed G6,
  against one of three without it, but each filed it as a known issue the target
  neither introduces nor worsens, so none reported it.
- **Making a gap the base already has the target's where the target extends
  it**, and, with the lookup hint, also where code the target adds or rewrites
  repeats it. No finding reported in 84 reviews with the first relied on it, and
  none of three cal.com-10967 reviews with both reported or mentioned G6.
