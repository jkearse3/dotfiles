# Import the consumer modules themselves, replacing only external dependencies.
# Their launcher/secret/sandbox composition remains the production composition.
{
  consumerModules,
  lib,
  pkgs,
  repositoryManifest,
  stub,
}:
let
  child =
    name:
    pkgs.writeShellApplication {
      inherit name;
      text = ''
        printf '%s\n' child >> "$CONSUMER_TRACE"
        env > "$TEST_ROOT/environment"
        printf '%s\0' "$@" > "$TEST_ROOT/argv"
        exit "''${CHILD_STATUS:-0}"
      '';
    };
  consumerPackages =
    manifest:
    let
      # Stands in for the nono feature's sandbox wrapper, recording that the
      # launch passed through it.
      mkNonoWrapper =
        {
          name,
          command,
          profile,
          allow,
        }:
        assert profile == "coding-agents";
        assert allow == [ ];
        pkgs.writeShellApplication {
          name = "nono-${name}";
          text = ''
            printf '%s\n' sandbox >> "$CONSUMER_TRACE"
            if [ "''${EXCLUDED+x}" = x ]; then
              echo 'excluded secret reached sandbox' >&2
              exit 99
            fi
            exec ${lib.escapeShellArg command} "$@"
          '';
        };
      args = {
        inherit lib;
        pkgs = pkgs // {
          llm-agents = {
            pi = child "pi";
            opencode = child "opencode";
          };
        };
        config.agents.shellPath = "${pkgs.bash}/bin/bash";
        mcpConfigs = { };
        mkAgentLaunchers = import consumerModules.mkAgentLaunchers {
          inherit lib pkgs mkNonoWrapper;
          mkSecretsWrapper = import ./mk-wrapper.nix {
            inherit lib manifest;
            pkgs = pkgs // {
              secretspec = stub;
            };
          };
          agentInteractivePolicy.shellExports = "export TEST_INTERACTIVE_POLICY=applied";
          agentLauncher =
            { commandLine, extraTmpdirVariables }:
            assert extraTmpdirVariables == [ ];
            ''
              printf '%s\n' launcher >> "$CONSUMER_TRACE"
              exec ${commandLine}
            '';
        };
      };
      pi = (import consumerModules.pi args).config.home.packages;
      opencode = (import consumerModules.opencode args).config.home.packages;
    in
    map lib.getExe (pi ++ opencode);
  requiredManifest = pkgs.writeText "required-consumers.toml" (
    builtins.replaceStrings [ "required = false" ] [ "required = true" ] (
      builtins.readFile repositoryManifest
    )
  );
  # An extra profile declaration tests filtering before reaching the sandbox.
  withExcludedSecret =
    manifest:
    pkgs.writeText "consumer-test.toml" ''
      ${builtins.readFile manifest}
      [profiles.other]
      EXCLUDED = { required = true }
    '';
in
{
  optional = consumerPackages (withExcludedSecret repositoryManifest);
  required = consumerPackages (withExcludedSecret requiredManifest);
}
