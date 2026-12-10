# shellcheck shell=bash
# `private_override` is set by `main` in `dotfiles-apps.sh`.
# shellcheck disable=SC2154

# The blueprint-diff command of `dotfiles-apps.sh`, which `package.nix` places
# before it in the same script: it reports what the working tree changes, from
# a base revision, in what each blueprint installs, so a refactor that should
# change nothing can be confirmed with one command. It reads the base through
# `git+file://…?rev=` as rules-tokens does, so nothing is checked out.

# Files whose content changes without any change to what they configure, left
# out of the file comparison:
# - `.home-manager-fonts-version` hashes the fonts' store paths, which move
#   whenever `home.packages` changes order.
blueprint_diff_ignored_files=(
	home-files/Library/Fonts/.home-manager-fonts-version
)

# Prints, as JSON, the derivation path of every configuration of `kind`
# (`home` or `system`) that flake `flake_ref` defines, keyed by configuration
# name. `source` names the flake in the error printed, with exit 2, when it
# does not evaluate.
blueprint_diff_derivations() {
	local flake_ref=$1
	local kind=$2
	local source=$3

	local attribute=homeConfigurations output=activationPackage
	if [[ $kind == system ]]; then
		attribute=darwinConfigurations
		output=system
	fi
	if ! nix eval --json --accept-flake-config "${private_override[@]}" "$flake_ref#$attribute" \
		--apply "configurations: builtins.mapAttrs (name: configuration: configuration.$output.drvPath) configurations"; then
		echo "error: could not evaluate the $kind configurations of $source" >&2
		exit 2
	fi
}

# Prints, as JSON, the names of the Homebrew taps, brews, and casks that
# nix-darwin configuration `name` of flake `flake_ref` installs.
blueprint_diff_homebrew() {
	local flake_ref=$1
	local name=$2

	nix eval --json --accept-flake-config "${private_override[@]}" \
		"$flake_ref#darwinConfigurations.\"$name\".config.homebrew" \
		--apply 'homebrew: { taps = map (tap: tap.name) homebrew.taps; brews = map (brew: brew.name) homebrew.brews; casks = map (cask: cask.name) homebrew.casks; }'
}

# Prints the files under the `directories` of build output `output`, following
# links, as paths relative to the output, sorted.
blueprint_diff_files() {
	local output=$1
	shift

	local directory
	for directory; do
		[[ ! -d $output/$directory ]] || find -L "$output/$directory" -type f -printf "$directory/%P\n"
	done | LC_ALL=C sort
}

# Prints the files under the `directories` added (`+`), removed (`-`), and
# changed (`~`) from build output `base` to `current`, other than
# `blueprint_diff_ignored_files`. Content is compared with store hashes
# normalized, so a file that differs only in its dependencies' hashes, such as
# a launchd plist naming the system's own store path, is unchanged. A file that
# resolves to the same store path on both sides is unchanged without reading
# it, which keeps comparing a profile's bin/ cheap.
blueprint_diff_file_changes() {
	local base=$1
	local current=$2
	shift 2

	LC_ALL=C comm <(blueprint_diff_files "$base" "$@") <(blueprint_diff_files "$current" "$@") |
		while IFS= read -r line; do
			local file=${line#$'\t'}
			file=${file#$'\t'}
			blueprint_diff_is_ignored "$file" && continue
			case $line in
			$'\t\t'*)
				[[ "$(readlink -f "$base/$file")" != "$(readlink -f "$current/$file")" ]] || continue
				cmp -s <(blueprint_diff_normalized "$base/$file") <(blueprint_diff_normalized "$current/$file") ||
					echo "  ~ $file"
				;;
			$'\t'*) echo "  + $file" ;;
			*) echo "  - $file" ;;
			esac
		done
}

# Succeeds when `file` is one of `blueprint_diff_ignored_files`.
blueprint_diff_is_ignored() {
	local ignored
	for ignored in "${blueprint_diff_ignored_files[@]}"; do
		[[ $1 == "$ignored" ]] && return 0
	done
	return 1
}

# Prints `file` with every store path's hash replaced, so two builds that
# differ only in dependency hashes compare equal. The C locale lets it read
# binaries, such as the executables under a profile's bin/.
blueprint_diff_normalized() {
	LC_ALL=C sed -E 's|/nix/store/[0-9a-z]{32}-|/nix/store/HASH-|g' "$1"
}

# Prints the differences between two built outputs of `kind`, `base` and
# `current`: their files (home-files, home-path/etc, and home-path/bin, or etc,
# Library, user, and sw/bin), their activation scripts, the package versions
# and sizes `nix store diff-closures` reports, and, for nix-darwin
# configuration `name`, its Homebrew packages, read from flakes `base_ref` and
# `.`. Prints nothing for a section without differences.
blueprint_diff_outputs() {
	local kind=$1
	local base=$2
	local current=$3
	local name=$4
	local base_ref=$5

	# Home Manager writes the session variables, PATH included, under
	# home-path/etc, which the shells source by store path. nix-darwin keeps
	# launchd plists under Library and per-user files under user, beside etc.
	# Each profile's bin/ is compared too, since diff-closures reports only
	# version and size changes, so a changed launcher or wrapper script of the
	# same version would otherwise go unreported.
	local files_directories=(home-files home-path/etc home-path/bin) packages_link=home-path
	if [[ $kind == system ]]; then
		files_directories=(etc Library user sw/bin)
		packages_link=sw
	fi

	local section
	section="$(blueprint_diff_file_changes "$base" "$current" "${files_directories[@]}")"
	[[ -z $section ]] || printf 'files:\n%s\n' "$section"

	section="$(diff -u --label base --label current <(blueprint_diff_normalized "$base/activate") \
		<(blueprint_diff_normalized "$current/activate") | sed 's/^/  /' || true)"
	[[ -z $section ]] || printf 'activate:\n%s\n' "$section"

	section="$(nix store diff-closures "$(readlink -f "$base/$packages_link")" "$(readlink -f "$current/$packages_link")" | sed 's/^/  /')"
	[[ -z $section ]] || printf 'packages:\n%s\n' "$section"

	if [[ $kind == system ]]; then
		local base_homebrew current_homebrew
		base_homebrew="$(blueprint_diff_homebrew "$base_ref" "$name")" || exit 2
		current_homebrew="$(blueprint_diff_homebrew . "$name")" || exit 2
		section="$(jq -rn --argjson base "$base_homebrew" --argjson current "$current_homebrew" '
			["taps", "brews", "casks"][] as $kind
			| (($current[$kind] - $base[$kind])[] | "  + \($kind | rtrimstr("s")) \(.)"),
				(($base[$kind] - $current[$kind])[] | "  - \($kind | rtrimstr("s")) \(.)")')"
		[[ -z $section ]] || printf 'homebrew:\n%s\n' "$section"
	fi
}

# Builds `installable` and prints its store path. Exits 2 when it fails.
blueprint_diff_build() {
	local installable=$1

	if ! nix build --no-link --print-out-paths --accept-flake-config "${private_override[@]}" "$installable"; then
		echo "error: could not build $installable" >&2
		exit 2
	fi
}

# Compares what each blueprint in `blueprint_ids`, or every blueprint when it
# is empty, installs at jj revision `base_rev` (a Git revision when jj does not
# manage the checkout) and in the working tree, for its Home Manager (`home`)
# and nix-darwin (`darwin`) configurations. A configuration whose derivation is
# the same on both sides is reported `unchanged` without building; the others
# are built on both sides and their differences printed. Exits 0 when every
# configuration is unchanged, 1 when any differs or exists on one side only,
# and 2 on an error.
blueprint_diff() {
	local base_rev=$1
	shift
	local blueprint_ids=("$@")
	if [[ ${#blueprint_ids[@]} -eq 0 ]]; then
		mapfile -t blueprint_ids < <(blueprint_ids)
	fi

	local base_commit
	base_commit="$(resolve_base_commit "$base_rev")" || exit 2
	local base_ref
	base_ref="git+file://$(revision_repository)?rev=$base_commit"
	echo "Comparing base $base_rev (${base_commit:0:12}) with the working tree"

	local is_changed="" kind
	for kind in home system; do
		local base_derivations current_derivations
		base_derivations="$(blueprint_diff_derivations "$base_ref" "$kind" "base revision '$base_rev'")" || exit 2
		current_derivations="$(blueprint_diff_derivations . "$kind" "the working tree")" || exit 2

		local label=$kind blueprint_id
		[[ $kind == home ]] || label=darwin
		for blueprint_id in "${blueprint_ids[@]}"; do
			local name base_derivation current_derivation
			if ! name="$(blueprint_output "$kind" "$blueprint_id")"; then
				echo "error: unknown blueprint '$blueprint_id'; run 'nix eval .#blueprints --apply builtins.attrNames' to list canonical IDs" >&2
				exit 2
			fi
			base_derivation="$(jq -r --arg name "$name" '.[$name] // empty' <<<"$base_derivations")"
			current_derivation="$(jq -r --arg name "$name" '.[$name] // empty' <<<"$current_derivations")"

			if [[ -z $base_derivation && -z $current_derivation ]]; then
				echo "error: neither the base nor the working tree defines $kind configuration '$name' of blueprint '$blueprint_id'" >&2
				exit 2
			elif [[ -z $base_derivation ]]; then
				echo "== $blueprint_id / $label: added"
				is_changed=1
			elif [[ -z $current_derivation ]]; then
				echo "== $blueprint_id / $label: removed"
				is_changed=1
			elif [[ $base_derivation == "$current_derivation" ]]; then
				echo "== $blueprint_id / $label: unchanged"
			else
				local attribute="homeConfigurations.\"$name\".activationPackage"
				[[ $kind == home ]] || attribute="darwinConfigurations.\"$name\".system"
				local base_output current_output report
				base_output="$(blueprint_diff_build "$base_ref#$attribute")" || exit 2
				current_output="$(blueprint_diff_build ".#$attribute")" || exit 2
				report="$(blueprint_diff_outputs "$kind" "$base_output" "$current_output" "$name" "$base_ref")" || exit 2
				if [[ -z $report ]]; then
					echo "== $blueprint_id / $label: rebuilt, nothing compared differs"
				else
					echo "== $blueprint_id / $label: changed"
					printf '%s\n' "$report"
					is_changed=1
				fi
			fi
		done
	done

	[[ -z $is_changed ]]
}
