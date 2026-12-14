#!/usr/bin/env bash
set -euC
umask 077
if [[ ! -e $1 && ! -L $1 ]]; then
	echo '{}' >"$1"
fi
