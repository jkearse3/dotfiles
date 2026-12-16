{
  argparse-completions,
  codex-worktree,
  commit-message,
  direnv-worktree,
  jujutsu,
  pkgs,
  worktree-include,
}:
let
  runtimePath = pkgs.lib.makeBinPath [
    pkgs.fzf
    pkgs.git
    codex-worktree
    commit-message
    direnv-worktree
    jujutsu
    worktree-include
  ];
in
pkgs.python3Packages.buildPythonApplication {
  pname = "jjx";
  version = "0.0.0";
  pyproject = true;

  src = ./.;
  build-system = [ pkgs.python3Packages.setuptools ];
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];
  nativeCheckInputs = [
    # argparse_completions.testing, which the completion tests drive the
    # shells with.
    argparse-completions
    codex-worktree
    commit-message
    jujutsu
    pkgs.fish
    pkgs.fzf
    pkgs.git
    pkgs.zsh
  ];

  # Static scripts generated from the parsers of jjx's commands.
  postInstall = ''
    argparse-completions --out completions
    installShellCompletion --cmd jjx \
      --fish completions/jjx.fish --zsh completions/_jjx
  '';

  postFixup = ''
    wrapProgram "$out/bin/jjx" --prefix PATH : "${runtimePath}"
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    export PATH="$out/bin:$PATH"

    # The tests use isolated fixtures, so the worktrees runner can spread
    # them across NIX_BUILD_CORES.
    PYTHONDONTWRITEBYTECODE=1 python3 ${../worktrees/tests/run_parallel.py}
    "$out/bin/jjx" --help >/dev/null
    for group in bookmark change description workspace worktree; do
      "$out/bin/jjx" "$group" --help >/dev/null
    done

    runHook postInstallCheck
  '';
}
