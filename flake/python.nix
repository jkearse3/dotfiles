# Provides `typeCheckingPython`, the Python interpreter Pyrefly checks the
# repository's Python against. Pyrefly resolves imports through the
# interpreter on PATH, so this one carries every third-party module the Python
# that `pyrefly.toml` checks imports: the `lint-python` check uses it, and the
# development shell puts it on PATH so editors' Pyrefly language servers
# resolve the same imports.
#
# The modules come from the `dependencies` of each package built with
# nixpkgs' Python builders, which `overridePythonAttrs` marks, so a package
# declares a third-party import once, in its `package.nix`.
{
  perSystem =
    { config, pkgs, ... }:
    let
      pythonPackages = builtins.filter (package: package ? overridePythonAttrs) (
        builtins.attrValues config.packages
      );
    in
    {
      _module.args.typeCheckingPython = pkgs.python3.withPackages (
        _: pkgs.lib.unique (builtins.concatMap (package: package.dependencies) pythonPackages)
      );
    };
}
