# Use Tokyo Night's own exports where available. Other clients can read the
# named colors from palette.json without loading Neovim at runtime.
{
  jq,
  neovim-unwrapped,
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
    nativeBuildInputs = [
      jq
      neovim-unwrapped
    ];
    passthru.ghosttyName = name;
  }
  ''
    mkdir -p "$out"
    ln -s ${theme}/extras/ghostty/${name} "$out/ghostty"
    ln -s ${theme}/extras/sublime/${name}.tmTheme "$out/tokyonight.tmTheme"
    test -s "$out/ghostty"
    test -s "$out/tokyonight.tmTheme"

    export HOME="$TMPDIR"
    nvim -u NONE -i NONE -l ${./palette.lua} ${theme} ${style} |
      jq -Se . > "$out/palette.json"
  ''
