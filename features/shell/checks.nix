{ pkgs, ... }:
let
  prompt = import ./starship.nix {
    inherit pkgs;
    inherit (pkgs) lib;
  };
  toml = pkgs.formats.toml { };
in
{
  jj-prompt =
    pkgs.runCommand "jj-prompt-check"
      {
        nativeBuildInputs = [
          pkgs.jujutsu
          pkgs.starship
        ]
        ++ prompt.home.packages;
        STARSHIP_CONFIG = toml.generate "starship.toml" prompt.programs.starship.settings;
      }
      ''
        export HOME="$TMPDIR/home" TERM=xterm-rex STARSHIP_SHELL=fish
        mkdir -p "$HOME"
        bash ${./test-jj-prompt.sh}
        touch "$out"
      '';
}
