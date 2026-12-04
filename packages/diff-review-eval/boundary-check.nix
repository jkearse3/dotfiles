# Fails when the reviewer boundary the evaluation's briefs carry no longer
# appears verbatim in diff-review's SKILL.md, ignoring whitespace, so the briefs
# keep standing in for the skill's own dispatch. It is not part of the package
# build, so an edit to SKILL.md never stops the program from building.
{ runCommand }:
runCommand "diff-review-eval-boundary" { } ''
  normalize() { tr -s '[:space:]' ' ' <"$1" | sed 's/^ //; s/ $//'; }
  boundary=$(normalize ${./src/diff_review_eval/data/reviewer-boundary.txt})
  skill=$(normalize ${../../modules/home/agents/skills/diff-review/SKILL.md})
  case "$skill" in
    *"$boundary"*) ;;
    *)
      echo "diff-review's SKILL.md no longer holds the reviewer boundary in" >&2
      echo "packages/diff-review-eval/src/diff_review_eval/data/reviewer-boundary.txt:" >&2
      echo "$boundary" >&2
      exit 1
      ;;
  esac
  touch "$out"
''
