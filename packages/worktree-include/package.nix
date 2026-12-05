{
  argparse-completions,
  git,
  pkgs,
}:
let
  inherit (pkgs) lib;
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
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # Static scripts generated from worktree-include's own parser.
  postInstall = ''
    argparse-completions worktree_include.cli:completion_parser \
      --name worktree-include --out completions --path src
    installShellCompletion --cmd worktree-include \
      --fish completions/worktree-include.fish \
      --zsh completions/_worktree-include
  '';

  postFixup = ''
    wrapProgram "$out/bin/worktree-include" \
      --set WORKTREE_INCLUDE_GIT "${git}/bin/git"
  '';

  # Python packages run their checks after fixup, so the tests drive the
  # installed, wrapped program.
  nativeCheckInputs = [
    # argparse_completions.testing, which the completion tests drive the
    # shells with.
    argparse-completions
    pkgs.fish
    git
    pkgs.python3Packages.unittestCheckHook
    pkgs.zsh
  ];
  unittestFlags = [
    "-s"
    "tests"
  ];
  preCheck = ''
    export WORKTREE_INCLUDE_PROGRAM="$out/bin/worktree-include"
    export PATH="$out/bin:$PATH"
  '';
  pythonImportsCheck = [ "worktree_include" ];

  meta = {
    inherit (project) description;
    mainProgram = "worktree-include";
  };
}
