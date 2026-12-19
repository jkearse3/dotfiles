# All clients use the same Markdown body. The reporting commands also read
# the rule names and ordered IDs to compare individual rules across revisions.
{ config, lib, ... }:
let
  files = lib.filterAttrs (name: type: type == "regular" && lib.hasSuffix ".md" name) (
    builtins.readDir ./rules
  );
  rulesById = lib.mapAttrs' (name: lib.nameValuePair "shared/${name}") config.agents.rules;
  readRule =
    id:
    builtins.readFile (rulesById.${id} or (throw "agents.ruleOrder: ordered rule ID not found: ${id}"));
  sections = map readRule config.agents.ruleOrder;
in
{
  options.agents = {
    rules = lib.mkOption {
      internal = true;
      type = lib.types.attrsOf lib.types.path;
      default = { };
      description = ''
        Markdown files discovered in `features/agents/rules` or contributed
        as `agents.rules.foo = ./bar.md;`, keyed by unique name without `.md`.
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
        Ordered `shared/<name>` IDs. Unlisted rules are omitted.
      '';
    };
    renderInstructions = lib.mkOption {
      internal = true;
      readOnly = true;
      type = lib.types.functionTo lib.types.str;
      description = "Render the shared instructions under the supplied Markdown title.";
    };
  };

  config.agents = {
    rules = lib.mapAttrs' (
      name: _: lib.nameValuePair (lib.removeSuffix ".md" name) ./rules/${name}
    ) files;
    renderInstructions = title: lib.concatStringsSep "\n\n" ([ "# ${title}" ] ++ sections) + "\n";
  };
}
