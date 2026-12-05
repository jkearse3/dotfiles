{
  argparse-completions,
  pkgs,
}:
pkgs.python3Packages.buildPythonApplication {
  pname = "commit-message";
  version = "0.0.0";
  pyproject = true;

  src = ./.;
  build-system = [ pkgs.python3Packages.setuptools ];

  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
  ];

  nativeCheckInputs = [
    # argparse_completions.testing, which the completion tests drive the
    # shells with.
    argparse-completions
    pkgs.fish
    pkgs.git
    pkgs.zsh
  ];

  # Static scripts generated from commit-message's own parser.
  postInstall = ''
    argparse-completions commit_message.cli:completion_parser \
      --name commit-message --out completions --path src
    installShellCompletion --cmd commit-message \
      --fish completions/commit-message.fish --zsh completions/_commit-message
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    COMMIT_MESSAGE="$out/bin/commit-message" \
      python3 -B -m unittest discover -s tests -p 'test_*.py'
    PATH="$out/bin:$PATH" \
      python3 -B -m unittest discover -s tests -p 'completion_test.py'
    "$out/bin/commit-message" format --help >/dev/null
    "$out/bin/commit-message" validate --help >/dev/null
    runHook postInstallCheck
  '';
}
