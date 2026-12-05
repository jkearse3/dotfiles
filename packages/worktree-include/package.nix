{
  argparse-completions,
  git,
  pkgs,
}:
pkgs.stdenvNoCC.mkDerivation {
  pname = "worktree-include";
  version = "0.0.0";

  src = ./.;

  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
    pkgs.python3Minimal
  ];
  nativeInstallCheckInputs = [
    pkgs.fish
    git
    pkgs.python3Minimal
    pkgs.zsh
  ];

  installPhase = ''
    runHook preInstall
    install -Dm755 worktree-include.py "$out/bin/worktree-include"
    patchShebangs "$out/bin/worktree-include"
    wrapProgram "$out/bin/worktree-include" \
      --set WORKTREE_INCLUDE_GIT "${git}/bin/git"
    runHook postInstall
  '';

  # Static scripts generated from worktree-include's own parser.
  postInstall = ''
    argparse-completions worktree-include.py:completion_parser \
      --name worktree-include --out completions
    installShellCompletion --cmd worktree-include \
      --fish completions/worktree-include.fish \
      --zsh completions/_worktree-include
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    WORKTREE_INCLUDE_PROGRAM="$out/bin/worktree-include" \
      python3 -B -m unittest discover -s tests -p 'test_*.py'
    # The completion tests import argparse_completions.testing, built for
    # the full python3 rather than the program's python3Minimal.
    PATH="$out/bin:$PATH" \
      PYTHONPATH="${argparse-completions}/${pkgs.python3.sitePackages}" \
      ${pkgs.python3.interpreter} -B -m unittest discover -s tests -p 'completion_test.py'
    "$out/bin/worktree-include" --help > /dev/null
    runHook postInstallCheck
  '';
}
