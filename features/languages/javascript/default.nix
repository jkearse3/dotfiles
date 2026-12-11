# JavaScript and TypeScript: Node, Bun, their language tools, and npm's global prefix.
{ config, pkgs, ... }:
{
  home = {
    packages = [
      pkgs.bun
      pkgs.eslint
      pkgs.nodejs
      pkgs.prettier
      pkgs.typescript
      pkgs.typescript-language-server
    ];
    sessionPath = [
      "${config.home.homeDirectory}/.npm-global/bin"
    ];
    file.".npmrc".text = # ini
      ''
        cache=${config.home.homeDirectory}/.cache/npm
        prefix=${config.home.homeDirectory}/.npm-global
      '';
  };
}
