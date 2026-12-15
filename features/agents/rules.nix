# The shared rule registry: Markdown rules every stitched agent instruction file
# draws from, and the order those files load them in.
{ lib, ... }:
let
  autoRegisterRules =
    dir:
    lib.mapAttrs'
      (name: _: {
        name = lib.removeSuffix ".md" name;
        value = dir + "/${name}";
      })
      (
        lib.filterAttrs (name: type: type == "regular" && lib.hasSuffix ".md" name) (builtins.readDir dir)
      );
in
{
  options.agents = {
    rules = lib.mkOption {
      internal = true;
      type = lib.types.attrsOf lib.types.path;
      default = { };
      description = ''
        Markdown rule files auto-registered from `features/agents/rules`,
        keyed by file name without the `.md` suffix. Stitched agent instruction
        files select rules by the `shared/<name>` IDs listed in
        `agents.ruleOrder`; source paths should point at Markdown files.

        Producers may also assign a path directly
        (`agents.rules.foo = ./bar.md;`).

        Rule names must be unique; defining the same name in two modules with
        different sources fails evaluation during normal Nix option merging.

        Rule load order comes from `agents.ruleOrder`, which every
        stitched consumer passes; the registry itself does not order rules. A
        registered rule that the order omits is silently dropped.
      '';
    };
    ruleOrder = lib.mkOption {
      internal = true;
      type = lib.types.listOf lib.types.str;
      default = [
        "shared/environment"
        "shared/shell-tools"
        "shared/communication"
        "shared/workflow"
        "shared/version-control"
      ];
      description = ''
        Fully qualified shared rule IDs in the order used by stitched agent
        instruction files.
      '';
    };
  };

  config.agents.rules = autoRegisterRules ./rules;
}
