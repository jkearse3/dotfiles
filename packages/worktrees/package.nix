{
  fzf,
  jjx,
  jujutsu,
  pkgs,
}:
pkgs.python3Packages.buildPythonApplication {
  pname = "worktrees";
  version = "0.0.0";
  pyproject = true;

  src = ./.;
  build-system = [ pkgs.python3Packages.setuptools ];
  nativeBuildInputs = [ pkgs.makeWrapper ];
  nativeCheckInputs = [
    jjx
    jujutsu
    pkgs.git
  ];

  # Rex installs itself outside Nix, so `rex` comes from the caller's PATH.
  # Tests replace fzf through $WORKTREES_FZF_PATH and rex with a fake on PATH.
  postFixup = ''
    wrapProgram "$out/bin/worktrees" \
      --set-default WORKTREES_FZF_PATH "${pkgs.lib.getExe fzf}" \
      --prefix PATH : "${
        pkgs.lib.makeBinPath [
          jjx
          jujutsu
        ]
      }"
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    WORKTREES_CLI="$out/bin/worktrees" python3 -B -m unittest discover -s tests -p 'test_*.py'
    for command in new open list reset close remove; do
      "$out/bin/worktrees" "$command" --help > /dev/null
    done
    runHook postInstallCheck
  '';

  meta = {
    description = "Reusable jj worktrees, each opened in terminal app sessions";
    mainProgram = "worktrees";
  };
}
