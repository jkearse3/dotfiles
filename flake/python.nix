# Provides `typeCheckingPython`, the Python interpreter Pyrefly checks the
# repository's Python against. Pyrefly resolves imports through the
# interpreter on PATH, so this one carries every third-party module the Python
# that `pyrefly.toml` checks imports: the `lint-python` check uses it, and the
# development shell puts it on PATH so editors' Pyrefly language servers
# resolve the same imports.
{
  perSystem =
    { pkgs, ... }:
    {
      _module.args.typeCheckingPython = pkgs.python3.withPackages (python3Packages: [
        python3Packages.tomlkit # For features/hunk/hunk-config-merge.py.
      ]);
    };
}
