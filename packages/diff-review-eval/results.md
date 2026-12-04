# diff-review evaluation results

The Baseline is the latest full-tier measurement of the skill, at the revision
it names; a skill change that lands without one leaves it as it was. Models,
cases, and judges change between runs, so compare a new version only with
variants run beside it in the same run, and use the Baseline for what the skill
caught when measured, not as a fixed bar. Tried and dropped lists ideas measured
and not kept, with the evidence, so they are not retried without new reason.

## Baseline

None yet: the first full-tier run of the skill as it lands goes here.

## Tried and dropped

- **A verifier that confirms each reviewer finding before it is reported**,
  removed in ssxvrpoo (feat(diff-review): drop the verifier and scope follow-up
  reviews). Run by hand on the 8 PR cases, the verifier's confirmed findings
  matched 15 of the benchmark's 45 known bugs (13 of 25 High or Critical), and
  the reviewer's raw findings without it matched 21 (17 of 25), with 1 of 76
  findings judged wrong.
