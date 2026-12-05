{
  pkgs,
}:
let
  inherit (pkgs) lib;
  # The name, version, and description are pyproject.toml's, so they are
  # stated once.
  inherit (lib.importTOML ./pyproject.toml) project;
in
pkgs.python3Packages.buildPythonApplication {
  pname = project.name;
  inherit (project) version;
  pyproject = true;

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./pyproject.toml
      ./src
      ./tests
    ];
  };

  build-system = [ pkgs.python3Packages.setuptools ];
  dependencies = [ pkgs.python3Packages.shtab ];

  # Programs run the wrapped command, which finds shtab itself, and import
  # argparse_completions.testing, which needs only the standard library.
  # Propagating shtab and python3 would put this python3 on the build PATH of
  # every program listing this package in nativeBuildInputs, where
  # patchShebangs would pick it.
  postFixup = ''
    rm "$out/nix-support/propagated-build-inputs"
    rmdir "$out/nix-support"
  '';

  # The tests generate scripts with this Python and complete them in real
  # fish and zsh.
  nativeCheckInputs = [
    pkgs.fish
    pkgs.python3Packages.unittestCheckHook
    pkgs.zsh
  ];
  # From the package root, so the tests import their fixtures as the
  # `fixtures` package under `tests`.
  unittestFlags = [
    "-s"
    "tests"
    "-t"
    "."
  ];
  pythonImportsCheck = [
    "argparse_completions"
    "argparse_completions.generate"
    "argparse_completions.testing"
  ];

  meta = {
    inherit (project) description;
    mainProgram = "argparse-completions";
  };
}
