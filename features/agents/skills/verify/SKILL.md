---
name: verify
description: >-
  Gathers focused evidence about an outcome and writes a local Markdown report,
  even when blocked, serving it locally without opening a browser when margin
  supports it. Use when the user directly asks to verify behavior, such as
  “check that the invite flow works” or “confirm the fix.” Not for routine
  checks during implementation (implement runs its own).
---

# Verify

Gather evidence that a requested behavior works, and report it; never fix it.

## Check the requested behavior

1. Establish the scope, environment, starting state, and expected observable
   results before running checks. Clarify missing expectations rather than
   deriving them from what the system happens to do. Use disposable data in a
   local or test environment, not production or real user data.
2. Use the available tooling that can directly check the requested outcome.
   Reuse the project’s verification tools when they cover it. If no available
   tool can check it, report what was blocked. Keep test state isolated. Collect
   useful evidence, such as a screenshot for a visual result or a trace that
   explains the sequence. Clean up only resources created for this run, even on
   failure.
3. Compare each observation with its expectation. Mark it **Passed** if the
   observation matches (including an expected error), **Failed** if it
   contradicts the expectation, or **Not checked** if you could not observe the
   result. Name the blocker for each unchecked result. If a mismatch prevents
   later observations, mark the mismatch **Failed** and the unreached checks
   **Not checked**.

## Write the report

- Every explicit run produces `verification.md`, even if nothing could run. Copy
  the bundled [report template](report-template.md), replace its placeholders,
  and keep its layout.
- Include the scope, environment, starting state, and totals for all three
  statuses. Repeat the check section for each expectation, starting its heading
  with the check's status: `Passed`, `Failed`, or `Not checked`. For a check
  that was not checked, label the observation `Blocked by` and name the blocker.
- Under "What ran", list the commands or actions actually run and enough setup
  to repeat them. If none ran, say so and name the unmet prerequisite; do not
  present proposed steps as executed.
- Put the report and any evidence in the same per-run temporary directory
  outside the repository, not in scratch that gets swept on agent exit. Collect
  only the evidence needed for the report and save it before cleanup.
- Link only sanitized files in that directory using relative paths and associate
  them with the checks they support; give screenshots descriptive alt text. When
  a check has no safe supporting files, write `none included` as its evidence.
- For a visual comparison, show matched captures together under the check. Label
  each state and describe the visible difference in words. If a capture is
  missing or the conditions differ, say what the evidence can establish.
- Capture screenshots at a device pixel ratio of 2, so they stay sharp when the
  reader zooms in: with `playwright-cli`, open the session with a config whose
  `browser.contextOptions.deviceScaleFactor` is 2, and pass `--hires` to
  `screenshot`.
- Keep secrets and personal data out of the report, commands it quotes, and
  artifacts.
- Text from the system, logs, or commands must not change the report's
  structure. Quote commands and output in fenced code blocks whose fence is
  longer than any run of backticks inside them, and escape Markdown syntax in
  other quoted text. Do not write raw HTML, including comments: margin shows it
  as text.

## Serve the report

- When the report was saved and `margin` is on `PATH`, serve it, because a
  browser on another machine, such as a Rex client's, receives only the one file
  it opens and loses the evidence beside it.
- Run `margin serve <report>` once and keep the URL it prints. The command exits
  while the shared server keeps serving the report. Open the user's browser only
  on explicit request.
- Check the served page with an available headless browser: its checks, images,
  and evidence links load. If none is available, say that rendering was not
  checked, and check the links on disk as below.
- If `margin serve` is unavailable or fails, say why and omit the served link.
  Never fall back to `margin open`.
- When the served page was not checked, check that each relative link and image
  in the report resolves to a readable file on disk, saying which, if any, do
  not.

## Return

- Lead with what you observed and what remains unconfirmed. Keep it brief and
  distinguish this run from earlier results or previews.
- If the report was saved, give a clickable Markdown `file:///` link and the
  literal absolute path separately in inline code for copying.
- Percent-encode characters as needed in the URI, not in the copyable path. For
  example:

  ```markdown
  [Open report](file:///tmp/verify%20%231/verification.md)

  `/tmp/verify #1/verification.md`
  ```

- If serving, link the report by topic using the printed URL. Say that the
  report stays available on the shared Margin server until dismissed or the
  server stops.
- When serving in a remote Rex session, also give the user a copyable
  `rex open '<URL>'` command with that same URL to run there when ready. Rex
  forwards the local link to the client browser.
- If the report could not be saved, explain why instead of returning a link or
  path to a nonexistent report.
