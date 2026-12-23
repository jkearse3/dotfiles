{
  lib,
  pkgs,
  ...
}:
let
  # Keep Neovim socket paths below macOS's limit when direnv lengthens TMPDIR.
  darwinRuntimeDirectoryWrapperArgs = lib.optionals pkgs.stdenv.hostPlatform.isDarwin [
    "--run"
    ''
      if [ -z "''${XDG_RUNTIME_DIR:-}" ]; then
        darwin_runtime_directory="$(/usr/bin/getconf DARWIN_USER_TEMP_DIR || true)"
        if [ -n "$darwin_runtime_directory" ]; then
          export XDG_RUNTIME_DIR="''${darwin_runtime_directory%/}"
        fi
      fi
    ''
  ];
in
{
  programs.neovim = {
    enable = true;
    extraWrapperArgs = darwinRuntimeDirectoryWrapperArgs;
    # Optional plugins land in the pack's `opt` directory, so nothing loads
    # until lib.config.run calls `:packadd` with each spec's plugin names.
    plugins = map (plugin: {
      inherit plugin;
      optional = true;
    }) (builtins.attrValues (import ./plugins.nix pkgs.vimPlugins));
    sideloadInitLua = true;
    withNodeJs = false;
    withPerl = false;
    withPython3 = false;
    withRuby = false;
  };

  home = {
    sessionVariables = {
      EDITOR = "nvim";
    };
    # A read-only store copy, so a generation never follows a checkout. Tests,
    # the README, and stylua.toml stay out.
    file.".config/nvim".source = lib.fileset.toSource {
      root = ./nvim;
      fileset = lib.fileset.unions [
        ./nvim/init.lua
        ./nvim/lua
        ./nvim/after
      ];
    };
  };
}
