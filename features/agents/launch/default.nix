{
  config,
  lib,
  pkgs,
  ...
}:
let
  agentInteractivePolicy = import ./interactive-policy.nix {
    inherit lib pkgs;
    agentInteractiveDenied = pkgs.repo.agent-interactive-denied;
  };
  agentLauncher = import ./session.nix {
    inherit lib pkgs;
    scratchSweep = pkgs.repo.scratch-sweep;
    exitSweepIdleFor = config.agents.scratchSweep.exitIdleFor;
  };
in
{
  options.agents.scratchSweep.exitIdleFor = lib.mkOption {
    internal = true;
    type = lib.types.str;
    default = "0";
    example = "2h";
    description = ''
      Duration passed to `scratch-sweep clean --idle-for` when an agent launcher
      exits and sweeps its launch's temp root: `0`, or a whole number followed
      by `s`, `m`, `h` or `d`. Build output written within that duration is
      kept. The default `0` removes all of it, since no other agent uses the
      exiting launch's root.
    '';
  };

  config = {
    assertions = [
      {
        assertion = builtins.match "0|[0-9]+[smhd]" config.agents.scratchSweep.exitIdleFor != null;
        message = "agents.scratchSweep.exitIdleFor must be 0 or a whole number followed by s, m, h or d, not ${builtins.toJSON config.agents.scratchSweep.exitIdleFor}";
      }
    ];

    _module.args.mkAgentLaunchers = import ./mkAgentLaunchers.nix {
      inherit
        lib
        pkgs
        agentInteractivePolicy
        agentLauncher
        ;
      mkNonoWrapper = config.nono.mkWrapper;
      mkSecretsWrapper = config.secrets.mkWrapper;
    };

    home.extraBuilderCommands = ''
      mkdir -p $out/state
      ln -s ${agentInteractivePolicy.check} $out/state/agent-interactive-policy-checked
    '';
  };
}
