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
  dependencies = [ pkgs.python3Packages.tomlkit ];
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # Static scripts generated from codex-worktree's own parser.
  postInstall = ''
    argparse-completions --out completions
    installShellCompletion --cmd codex-worktree \
      --fish completions/codex-worktree.fish \
      --zsh completions/_codex-worktree
  '';

  postFixup = ''
    wrapProgram "$out/bin/codex-worktree" \
      --set CODEX_WORKTREE_GIT "${git}/bin/git"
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
    export PATH="$out/bin:$PATH"
  '';
  pythonImportsCheck = [ "codex_worktree" ];

  meta = {
    inherit (project) description;
    mainProgram = "codex-worktree";
  };
}
