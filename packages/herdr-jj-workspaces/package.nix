{
  argparse-completions,
  fzf,
  herdr-app,
  herdr-core,
  jjx,
  jujutsu,
  pkgs,
}:
pkgs.python3Packages.buildPythonApplication {
  pname = "herdr-jj-workspace";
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
    jjx
    jujutsu
    pkgs.fish
    pkgs.git
    pkgs.zsh
  ];

  # Static scripts generated from herdr-jj-workspace's own parser.
  postInstall = ''
    argparse-completions herdr_jj_workspace.cli:completion_parser \
      --name herdr-jj-workspace --out completions --path src
    installShellCompletion --cmd herdr-jj-workspace \
      --fish completions/herdr-jj-workspace.fish \
      --zsh completions/_herdr-jj-workspace
  '';

  # herdr-app and hc come last on PATH, so the profile's hc and tests' fake
  # executables win. Tests replace fzf through $HERDR_JJ_WORKSPACE_FZF_PATH.
  postFixup = ''
    wrapProgram "$out/bin/herdr-jj-workspace" \
      --set-default HERDR_JJ_WORKSPACE_FZF_PATH "${pkgs.lib.getExe fzf}" \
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
    HERDR_JJ_WORKSPACE="$out/bin/herdr-jj-workspace" \
      python3 -B -m unittest discover -s tests -p 'test_*.py'
    for command in add remove prompt-add prompt-remove; do
      "$out/bin/herdr-jj-workspace" "$command" --help > /dev/null
    done
    runHook postInstallCheck
  '';

  passthru.skill = ./skill;

  meta = {
    description = "Create and remove jj workspaces as Herdr app spaces";
    mainProgram = "herdr-jj-workspace";
  };
}
