{
  argparse-completions,
  fzf,
  herdr-app,
  herdr-core,
  jjx,
  jujutsu,
  lsof,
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
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # Static scripts generated from worktrees' own parser: Tab runs worktrees
  # only to list worktree and repository names.
  postInstall = ''
    argparse-completions worktrees.cli:completion_parser \
      --name worktrees --out completions --path src
    installShellCompletion --cmd worktrees \
      --fish completions/worktrees.fish --zsh completions/_worktrees
  '';

  # Rex installs itself outside Nix, so `rex` comes from the caller's PATH.
  # herdr-app and hc come last on PATH, so the caller's and tests' fake
  # executables win. Tests replace fzf and lsof through $WORKTREES_FZF_PATH and
  # $WORKTREES_LSOF_PATH, and rex, herdr-app, and hc with fakes on PATH.
  postFixup = ''
    wrapProgram "$out/bin/worktrees" \
      --set-default WORKTREES_FZF_PATH "${lib.getExe fzf}" \
      --set-default WORKTREES_LSOF_PATH "${lib.getExe lsof}" \
      --prefix PATH : "${
        lib.makeBinPath [
          jjx
          jujutsu
        ]
      }" \
      --suffix PATH : "${
        lib.makeBinPath [
          herdr-app
          herdr-core
        ]
      }"
  '';

  # Python packages run their checks after fixup, so the tests drive the
  # installed, wrapped worktrees: $WORKTREES_CLI names it, and the completion
  # tests call it by name from PATH, as an interactive shell would.
  nativeCheckInputs = [
    # argparse_completions.testing, which the completion tests drive the
    # shells with.
    argparse-completions
    jjx
    jujutsu
    pkgs.fish
    pkgs.git
    pkgs.python3Packages.unittestCheckHook
    pkgs.zsh
  ];
  # From the package root, so the tests import as the `tests` package and
  # share its `support` module.
  unittestFlags = [
    "-s"
    "tests"
    "-t"
    "."
  ];
  preCheck = ''
    export WORKTREES_CLI="$out/bin/worktrees"
    export PATH="$out/bin:$PATH"
  '';
  pythonImportsCheck = [ "worktrees" ];

  meta = {
    inherit (project) description;
    mainProgram = "worktrees";
  };
}
