#!/usr/bin/env bash
# The generated entrypoint supplies mode and codex. Select the policy here,
# after nono has started, rather than trusting the outer launcher's name.
: "${mode:?}" "${codex:?}"
permissions=(--approve-for-me)
if [[ $mode == nono && -z ${NONO_WRAPPER_DISABLE:-} && -f ${NONO_CAP_FILE:-} && -r ${NONO_CAP_FILE:-} ]]; then
	permissions=(--dangerously-bypass-approvals-and-sandbox)
fi

# An explicit permission choice replaces the entire preset.
check_config() {
	local key=${1%%=*}
	case "${key//[[:space:]]/}" in
	approval_policy | approvals_reviewer | sandbox_mode | default_permissions) permissions=() ;;
	esac
}

# Select embedded mode explicitly to avoid a daemon fallback warning.
embedded=(--no-daemon)
profile=()
if [[ ${CODEX_HOME:-$HOME/.codex} == "$HOME/.codex" && -f $HOME/.codex/dotfiles.config.toml ]]; then
	profile=(--profile dotfiles)
fi
command_pending=true
pending=
for arg in "$@"; do
	if [[ -n $pending ]]; then
		if [[ $pending == config ]]; then
			check_config "$arg"
		fi
		pending=
		continue
	fi
	case "$arg" in
	--) break ;;
	--no-daemon) embedded=() ;;
	--remote | --remote=* | --cloud) exec "$codex" "$@" ;;
	--approve-for-me | --not-so-yolo | --dangerously-bypass-approvals-and-sandbox | --yolo)
		permissions=()
		;;
	-a | --ask-for-approval | -s | --sandbox)
		permissions=()
		pending=value
		;;
	-a?* | --ask-for-approval=* | -s?* | --sandbox=*) permissions=() ;;
	-c | --config) pending=config ;;
	-c=*) check_config "${arg#-c=}" ;;
	-c?*) check_config "${arg#-c}" ;;
	--config=*) check_config "${arg#--config=}" ;;
	-p | --profile)
		profile=()
		pending=value
		;;
	-p?* | --profile=*) profile=() ;;
	--enable | --disable | --remote-auth-token-env | --env | -i | --image | -m | --model | --local-provider | -C | --cd | --add-dir)
		pending=value
		;;
	-*) ;;
	*)
		if "$command_pending"; then
			command_pending=false
			case "$arg" in
			agents | remote-control | app-server | queue) exec "$codex" "$@" ;;
			esac
		fi
		;;
	esac
done
exec "$codex" "${embedded[@]}" "${permissions[@]}" "${profile[@]}" \
	-c features.omit_skill_descriptions=false -c allow_login_shell=false "$@"
