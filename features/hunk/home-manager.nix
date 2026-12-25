{
  config,
  lib,
  pkgs,
  ...
}:
{
  home = {
    packages = [ pkgs.llm-agents.hunk ];

    # Hunk saves view preferences to its only user config, so the file has to stay
    # writable. What it saved wins over the settings declared here, which fill in
    # what is missing at each switch.
    activation.hunkConfig = lib.hm.dag.entryAfter [ "linkGeneration" ] (
      lib.hm.generators.mkImpureConfigMerger {
        inherit pkgs;
        format = "toml";
        empty = "{}";
        jqOperation = "$static * $dynamic";
        path = "${config.xdg.configHome}/hunk/config.toml";
        staticSettings = (pkgs.formats.toml { }).generate "hunk-config" {
          theme = "tokyo-night";
        };
        mode = "600";
      }
    );
  };
}
