{
  argparse-completions,
  fzf,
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
    argparse-completions --out completions
    installShellCompletion --cmd worktrees \
      --fish completions/worktrees.fish --zsh completions/_worktrees
    install -Dm444 ${./skills/worktrees/SKILL.md} "$out/share/skills/worktrees/SKILL.md"
  '';

  # Rex installs itself outside Nix, so `rex` comes from the caller's PATH.
  # Tests replace fzf and lsof through $WORKTREES_FZF_PATH and
  # $WORKTREES_LSOF_PATH, and rex with a fake on PATH.
  postFixup = ''
    wrapProgram "$out/bin/worktrees" \
      --set-default WORKTREES_FZF_PATH "${lib.getExe fzf}" \
      --set-default WORKTREES_LSOF_PATH "${lib.getExe lsof}" \
      --prefix PATH : "${
        lib.makeBinPath [
          jjx
          jujutsu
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
    pkgs.zsh
  ];
  preCheck = ''
    export WORKTREES_CLI="$out/bin/worktrees"
    export PATH="$out/bin:$PATH"
  '';
  # Each test builds its own temporary home and repositories, so the runner
  # of jjx runs them side by side across $NIX_BUILD_CORES processes; one at a time
  # they take minutes. It runs from the package root, so the tests import as
  # the `tests` package and share its `support` module.
  checkPhase = ''
    runHook preCheck
    ${pkgs.python3Packages.python.interpreter} ${../jjx/tests/run_parallel.py}
    runHook postCheck
  '';
  pythonImportsCheck = [ "worktrees" ];

  meta = {
    inherit (project) description;
    mainProgram = "worktrees";
  };
}
