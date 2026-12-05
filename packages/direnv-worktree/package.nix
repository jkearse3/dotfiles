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

  # Static scripts generated from direnv-worktree's own parser.
  postInstall = ''
    argparse-completions direnv_worktree.cli:completion_parser \
      --name direnv-worktree --out completions --path src
    installShellCompletion --cmd direnv-worktree \
      --fish completions/direnv-worktree.fish \
      --zsh completions/_direnv-worktree
  '';

  postFixup = ''
    wrapProgram "$out/bin/direnv-worktree" \
      --set DIRENV_WORKTREE_DIRENV "${pkgs.direnv}/bin/direnv" \
      --set DIRENV_WORKTREE_GIT "${git}/bin/git" \
      --prefix PATH : ${
        lib.makeBinPath [
          pkgs.coreutils
          pkgs.direnv
          git
          pkgs.python3
        ]
      }
  '';

  # Python packages run their checks after fixup, so the tests drive the
  # installed program.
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
    export DIRENV_WORKTREE_BIN="$out/bin"
    export DIRENV_WORKTREE_PROGRAM="$out/bin/.direnv-worktree-wrapped"
    export PATH="$out/bin:$PATH"
  '';
  pythonImportsCheck = [ "direnv_worktree" ];

  meta = {
    inherit (project) description;
    mainProgram = "direnv-worktree";
  };
}
