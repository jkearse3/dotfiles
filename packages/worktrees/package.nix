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
  dependencies = [ pkgs.python3Packages.argcomplete ];
  nativeBuildInputs = [
    pkgs.installShellFiles
    pkgs.makeWrapper
    # register-python-argcomplete, which writes the completion scripts.
    pkgs.python3Packages.argcomplete
  ];
  nativeCheckInputs = [
    jjx
    jujutsu
    pkgs.fish
    pkgs.git
    pkgs.zsh
  ];

  # Generic argcomplete scripts: on each completion request they run
  # worktrees, which completes from its own argparse parser.
  #
  # argcomplete's zsh script hands worktrees the whole edit line ($BUFFER) and
  # drops only its first word, so after `true; `, `X=1 `, or `time ` the parser
  # sees the wrong words. It gets the words of the command being completed
  # instead, with the cursor placed after the current word's typed part.
  postInstall = ''
    register-python-argcomplete --shell fish worktrees > worktrees.fish
    register-python-argcomplete --shell zsh worktrees > _worktrees
    substituteInPlace _worktrees \
      --replace-fail 'COMP_LINE="$BUFFER"' 'COMP_LINE="''${(j: :)words}"' \
      --replace-fail 'COMP_POINT="$CURSOR"' 'COMP_POINT="$(( ''${#''${(j: :)words[1,CURRENT-1]}} + 1 + ''${#PREFIX} ))"'
    installShellCompletion --cmd worktrees --fish worktrees.fish --zsh _worktrees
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
    fish -n "$out/share/fish/vendor_completions.d/worktrees.fish"
    zsh -n "$out/share/zsh/site-functions/_worktrees"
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
