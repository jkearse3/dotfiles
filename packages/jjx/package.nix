{
  argparse-completions,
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
    commit-message
    jujutsu
    pkgs.fish
    pkgs.fzf
    pkgs.git
    pkgs.zsh
  ];

  # Static scripts generated from the parsers of jjx's commands.
  postInstall = ''
    argparse-completions jjx.cli:completion_parser \
      --name jjx --out completions --path src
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

    python3 -B -m unittest discover -s tests -t . -p 'test_*.py'
    python3 -B -m unittest discover -s tests/jjx -t . -p 'completion_test.py'
    "$out/bin/jjx" --help >/dev/null
    for group in bookmark change description workspace worktree; do
      "$out/bin/jjx" "$group" --help >/dev/null
    done

    runHook postInstallCheck
  '';
}
