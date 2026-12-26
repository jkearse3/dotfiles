#!/usr/bin/env bash

# Read one recorded state without snapshotting the working copy. Prefer a
# bookmark on @ or a descendant, then the nearest bookmarked ancestors.
# Each bookmark gets its own line. substr(0) turns a RefSymbol into its
# unquoted name. stringify strips jj's colors only from the bookmark list.
prompt=$(jj log --ignore-working-copy --no-graph --color=always -r @ -T '
with(revset("roots(@:: & bookmarks())"), |ahead|
  concat(
    change_id.shortest(8), " ", if(conflict, "1", "0"), " ", if(empty, "1", "0"), "\n",
    if(ahead,
      "↓ " ++ revset("@..roots(@:: & bookmarks())").len(),
      "↑ " ++ revset("heads(::@ & bookmarks())::@ ~ heads(::@ & bookmarks())").len()
    ), "\n",
    stringify(if(ahead, ahead, revset("heads(::@ & bookmarks())"))
      .map(|c| c.local_bookmarks().map(|b| b.name().substr(0)).join("\n")).join("\n"))
  )
)')
{
	read -r change_id has_conflict is_empty
	read -r direction distance
	mapfile -t bookmarks
} <<<"$prompt"

# The jj segment stays hidden when there is no reachable bookmark.
((${#bookmarks[@]})) || exit 0

COLOR_RESET=$'\033[0m'
COLOR_BOLD_PURPLE=$'\033[1;35m'
COLOR_CYAN=$'\033[0;36m'
COLOR_BOLD_RED=$'\033[1;31m'
COLOR_BOLD_YELLOW=$'\033[1;33m'

bookmark=${bookmarks[0]}
if ((${#bookmarks[@]} > 1)); then
	bookmark+="(+$((${#bookmarks[@]} - 1))b)"
fi
segments=("${COLOR_BOLD_PURPLE}on ${bookmark}${COLOR_RESET}")
if ((distance > 0)); then
	segments+=("${COLOR_CYAN}${direction}${distance}${COLOR_RESET}")
fi
segments+=("$change_id")
if [[ $has_conflict == "1" ]]; then
	segments+=("${COLOR_BOLD_RED}×${COLOR_RESET}")
fi
if [[ $is_empty == "0" ]]; then
	segments+=("${COLOR_BOLD_YELLOW}●${COLOR_RESET}")
fi
printf '%s' "${segments[*]}"
