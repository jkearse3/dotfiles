{
  fzf,
  herdr-app,
  herdr-core,
  jjx,
  jujutsu,
  lsof,
  pkgs,
}:
pkgs.python3Packages.buildPythonApplication {
  pname = "worktrees";
  version = "0.0.0";
  pyproject = true;

  src = ./.;
  build-system = [ pkgs.python3Packages.setuptools ];
  nativeBuildInputs = [
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];
  nativeCheckInputs = [
    jjx
    jujutsu
    pkgs.fish
    pkgs.git
    pkgs.zsh
  ];

  postInstall = ''
    installShellCompletion --cmd worktrees \
      --fish completions/worktrees.fish \
      --zsh completions/_worktrees
  '';

  # Rex installs itself outside Nix, so `rex` comes from the caller's PATH.
  # herdr-app and hc come last on PATH, so the caller's and tests' fake
  # executables win. Tests replace fzf and lsof through $WORKTREES_FZF_PATH and
  # $WORKTREES_LSOF_PATH, and rex, herdr-app, and hc with fakes on PATH.
  postFixup = ''
    wrapProgram "$out/bin/worktrees" \
      --set-default WORKTREES_FZF_PATH "${pkgs.lib.getExe fzf}" \
      --set-default WORKTREES_LSOF_PATH "${pkgs.lib.getExe lsof}" \
      --prefix PATH : "${
        pkgs.lib.makeBinPath [
          jjx
          jujutsu
        ]
      }" \
      --suffix PATH : "${
        pkgs.lib.makeBinPath [
          herdr-app
          herdr-core
        ]
      }"
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    WORKTREES_CLI="$out/bin/worktrees" python3 -B -m unittest discover -s tests -p 'test_*.py'
    # The completions call worktrees by name, as an interactive shell would.
    PATH="$out/bin:$PATH" python3 -B -m unittest discover -s tests -p 'completion_test.py'
    fish -n completions/worktrees.fish
    zsh -n completions/_worktrees
    for command in new open rename list reset close remove repo "repo add" "repo rename" "repo remove" "repo list" "repo migrate"; do
      # Unquoted, so "repo add" splits into the command and its subcommand.
      "$out/bin/worktrees" $command --help > /dev/null
    done
    runHook postInstallCheck
  '';

  meta = {
    description = "Reusable jj worktrees of registered repositories, each opened in terminal app sessions and spaces";
    mainProgram = "worktrees";
  };
}
