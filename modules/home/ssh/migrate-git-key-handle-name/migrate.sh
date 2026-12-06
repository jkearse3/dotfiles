#!/usr/bin/env bash

# Moves the git key's handle from its pre-rename name, OLD_HANDLE, to
# NEW_HANDLE, each with its `.pub` beside it. The old pair is movable only when
# both of its files exist and neither new name is taken, so a partial pair or a
# handle already installed under the new name is never overwritten.
#
# `check` exits 0 when the switch can go ahead, because the new pair exists or
# the old pair is movable, and 1 otherwise; it changes nothing. `migrate` moves
# a movable old pair, printing one line per file it moves, and otherwise
# changes and prints nothing, so a second run is silent.

set -euo pipefail

if [[ $# -ne 3 || ($1 != check && $1 != migrate) ]]; then
	echo "usage: migrate-git-key-handle-name {check|migrate} <OLD_HANDLE> <NEW_HANDLE>" >&2
	exit 2
fi

mode=$1
old_handle=$2
new_handle=$3

old_pair_movable() {
	[[ -f $old_handle && -f $old_handle.pub ]] &&
		[[ ! -e $new_handle && ! -L $new_handle ]] &&
		[[ ! -e $new_handle.pub && ! -L $new_handle.pub ]]
}

case $mode in
check)
	if [[ -f $new_handle && -f $new_handle.pub ]] || old_pair_movable; then
		exit 0
	fi
	exit 1
	;;
migrate)
	if old_pair_movable; then
		for suffix in "" .pub; do
			mv -- "$old_handle$suffix" "$new_handle$suffix"
			echo "moved $old_handle$suffix to $new_handle$suffix"
		done
	fi
	;;
esac
