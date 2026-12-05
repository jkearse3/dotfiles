{
  argparse-completions,
  pkgs,
}:
pkgs.stdenvNoCC.mkDerivation {
  pname = "scratch-sweep";
  version = "0-unstable";

  src = ./.;

  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
    pkgs.python3
  ];
  nativeInstallCheckInputs = [
    pkgs.fish
    pkgs.zsh
  ];

  dontConfigure = true;
  dontBuild = true;

  installPhase = ''
    runHook preInstall

    install -Dm755 scratch_sweep.py "$out/bin/scratch-sweep"
    patchShebangs "$out/bin/scratch-sweep"
    # `lsof` is pinned because the script parses its output format and macOS
    # ships a different build. `ps` is the system one, which prints the
    # path each process was executed with on macOS.
    wrapProgram "$out/bin/scratch-sweep" \
      --prefix PATH : ${
        pkgs.lib.makeBinPath [
          pkgs.lsof
        ]
      }

    runHook postInstall
  '';

  # Static scripts generated from scratch-sweep's own parser.
  postInstall = ''
    argparse-completions scratch_sweep.py:completion_parser \
      --name scratch-sweep --out completions
    installShellCompletion --cmd scratch-sweep \
      --fish completions/scratch-sweep.fish --zsh completions/_scratch-sweep
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck

    python3 -B scratch_sweep_test.py
    # argparse_completions.testing drives the shells for the completion tests.
    PATH="$out/bin:$PATH" \
      PYTHONPATH="${argparse-completions}/${pkgs.python3.sitePackages}" \
      python3 -B -m unittest scratch_sweep_completion_test
    "$out/bin/scratch-sweep" --help >/dev/null

    runHook postInstallCheck
  '';
}
