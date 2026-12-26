# Tokyo Night's OpenCode export lists the named colors separately from the
# UI roles. Claude, Codex and tmux use those colors with their own roles.
{
  jq,
  runCommandLocal,
  vimPlugins,
}:
let
  style = "night";
  theme = vimPlugins.tokyonight-nvim;
  name = "tokyonight_${style}";
in
runCommandLocal "tokyonight-${style}"
  {
    nativeBuildInputs = [ jq ];
    passthru.ghosttyName = name;
  }
  ''
    mkdir -p "$out"
    ln -s ${theme}/extras/ghostty/${name} "$out/ghostty"
    ln -s ${theme}/extras/sublime/${name}.tmTheme "$out/tokyonight.tmTheme"
    test -s "$out/ghostty"
    test -s "$out/tokyonight.tmTheme"

    jq -Se '.defs' ${theme}/extras/opencode/${name}.json > "$out/palette.json"
  ''
