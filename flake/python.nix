# Provides `typeCheckingPython`, the Python interpreter Pyrefly checks the
# repository's Python against. Pyrefly resolves imports through the
# interpreter on PATH, so this one carries every third-party module the
# repository's Python imports: the `lint-python` check uses it, and the
# development shell puts it on PATH so editors' Pyrefly language servers
# resolve the same imports. A package that adds a third-party import adds it
# here too.
{
  perSystem =
    { unstablePkgs, ... }:
    {
      _module.args.typeCheckingPython = unstablePkgs.python3.withPackages (pythonPackages: [
        # worktrees' shell completion.
        pythonPackages.argcomplete
      ]);
    };
}
