# Runs the Neovim specs against the plugin derivations Home Manager installs.
# The plugins sit under the default `site` packpath because
# plenary's child Neovim processes reject an extended packpath.
#
# The feature's `checks.nix` registers this as the `neovim-lua-specs` check.
{
  fzf,
  git,
  jj-ensure,
  jq,
  jujutsu,
  lib,
  neovim-unwrapped,
  runCommand,
  vimPlugins,
}:
let
  neovimPlugins = import ../../plugins.nix vimPlugins;

  # Every file of the tests but this runner, so editing it does not change the
  # tested source.
  neovimTestSource = lib.fileset.toSource {
    root = ./..;
    fileset = lib.fileset.unions [
      ../lua
      ./README.md
      ./config
      ./lib
      ./minimal_init.lua
    ];
  };
in
runCommand "neovim"
  {
    nativeBuildInputs = [
      neovim-unwrapped
      git
      jujutsu
      fzf
      jq
      jj-ensure
    ];
  }
  ''
    export HOME="$TMPDIR/home"
    export XDG_CONFIG_HOME="$TMPDIR/xdg/config"
    export XDG_DATA_HOME="$TMPDIR/xdg/data"
    export XDG_STATE_HOME="$TMPDIR/xdg/state"
    export XDG_CACHE_HOME="$TMPDIR/xdg/cache"
    mkdir -p "$HOME" "$XDG_CONFIG_HOME" "$XDG_DATA_HOME" "$XDG_STATE_HOME" "$XDG_CACHE_HOME"

    plugin_dir="$XDG_DATA_HOME/nvim/site/pack/test/opt"
    mkdir -p "$plugin_dir"
    ln -s ${neovimPlugins."plenary.nvim"} "$plugin_dir/plenary.nvim"
    ln -s ${neovimPlugins."fzf-lua"} "$plugin_dir/fzf-lua"
    ln -s ${neovimPlugins."vim-test"} "$plugin_dir/vim-test"
    ln -s ${neovimPlugins."nvim-dap"} "$plugin_dir/nvim-dap"
    ln -s ${neovimPlugins."gitsigns.nvim"} "$plugin_dir/gitsigns.nvim"

    cp -R ${neovimTestSource} "$TMPDIR/nvim"
    chmod -R u+w "$TMPDIR/nvim"
    cd "$TMPDIR/nvim"

    nvim --headless -u tests/minimal_init.lua -i NONE \
      -c "lua require('plenary.test_harness').test_directory('tests', { sequential = true, minimal_init = 'tests/minimal_init.lua' })"

    touch "$out"
  ''
