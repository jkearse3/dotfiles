#!/usr/bin/env bash
# Reads ast-grep's JSON stream of feature-parent-path matches on standard input
# and fails for each path that resolves outside `features/<name>/` for the file
# at `features/<name>/…`, saying what to do instead. Run from the repository
# root.

set -euo pipefail

failed=0
while IFS=$'\t' read -r file line text; do
	feature_dir=$(cut -d/ -f1-2 <<<"$file")
	resolved=$(realpath -m --relative-to=. "$(dirname "$file")/$text")
	if [[ $resolved != "$feature_dir" && $resolved != "$feature_dir"/* ]]; then
		cat >&2 <<MESSAGE
error[feature-parent-path]: $file:$line: $text resolves to $resolved, outside $feature_dir.
  A feature reads only files in its own directory, so it can change without breaking others.
  - For another feature's value, add that feature to \`requires\` in $feature_dir/default.nix and read the option it declares.
  - For a repository file outside features/, name it in flake/repo-files.nix and read it from config.dotfiles.repoFiles.
  - For a package, take it from pkgs.
MESSAGE
		failed=1
	fi
done < <(jq -r '[.file, (.range.start.line + 1 | tostring), .text] | @tsv')
exit "$failed"
