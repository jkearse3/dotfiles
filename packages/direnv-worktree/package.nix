{
  argparse-completions,
  git,
  pkgs,
}:
pkgs.stdenvNoCC.mkDerivation {
  pname = "direnv-worktree";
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
    install -Dm755 direnv-worktree.py "$out/bin/direnv-worktree"
    patchShebangs "$out/bin/direnv-worktree"
    wrapProgram "$out/bin/direnv-worktree" \
      --set DIRENV_WORKTREE_DIRENV "${pkgs.direnv}/bin/direnv" \
      --set DIRENV_WORKTREE_GIT "${git}/bin/git" \
      --prefix PATH : ${
        pkgs.lib.makeBinPath [
          pkgs.coreutils
          pkgs.direnv
          git
          pkgs.python3Minimal
        ]
      }
    runHook postInstall
  '';

  # Static scripts generated from direnv-worktree's own parser.
  postInstall = ''
    argparse-completions direnv-worktree.py:completion_parser \
      --name direnv-worktree --out completions
    installShellCompletion --cmd direnv-worktree \
      --fish completions/direnv-worktree.fish \
      --zsh completions/_direnv-worktree
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    DIRENV_WORKTREE_BIN="$out/bin" \
      DIRENV_WORKTREE_PROGRAM="$out/bin/.direnv-worktree-wrapped" \
      python3 -B -m unittest discover -s tests -p 'test_*.py'
    # The completion tests import argparse_completions.testing, built for
    # the full python3 rather than the program's python3Minimal.
    PATH="$out/bin:$PATH" \
      PYTHONPATH="${argparse-completions}/${pkgs.python3.sitePackages}" \
      ${pkgs.python3.interpreter} -B -m unittest discover -s tests -p 'completion_test.py'
    runHook postInstallCheck
  '';
}
