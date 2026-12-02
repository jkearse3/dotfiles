{
  fzf,
  herdr-app,
  herdr-core,
  jjx,
  jujutsu,
  lsof,
  pkgs,
}:
let
  inherit (pkgs) lib;
in
pkgs.buildGoModule {
  pname = "worktrees";
  version = "0.0.0";

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./.golangci.yml
      ./go.mod
      ./go.sum
      ./main.go
      ./internal
      ./tests
    ];
  };

  vendorHash = "sha256-3Ei1hS9iW134frWdbvHN1rNsN3i1NiX1aydomdxeQUo=";

  nativeBuildInputs = [
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # cobra's own scripts, unmodified: on each completion request they run
  # worktrees __complete with the words of the command being completed.
  postInstall = ''
    installShellCompletion --cmd worktrees \
      --fish <("$out/bin/worktrees" completion fish) \
      --zsh <("$out/bin/worktrees" completion zsh)
  '';

  # Rex installs itself outside Nix, so `rex` comes from the caller's PATH.
  # herdr-app and hc come last on PATH, so the caller's and tests' fake
  # executables win. Tests replace fzf and lsof through $WORKTREES_FZF_PATH and
  # $WORKTREES_LSOF_PATH, and rex, herdr-app, and hc with fakes on PATH.
  postFixup = ''
    wrapProgram "$out/bin/worktrees" \
      --set-default WORKTREES_FZF_PATH "${lib.getExe fzf}" \
      --set-default WORKTREES_LSOF_PATH "${lib.getExe lsof}" \
      --prefix PATH : "${
        lib.makeBinPath [
          jjx
          jujutsu
        ]
      }" \
      --suffix PATH : "${
        lib.makeBinPath [
          herdr-app
          herdr-core
        ]
      }"
  '';

  # The Python tests are the acceptance suite: they drive the installed,
  # wrapped worktrees, which install checks run after fixup to reach.
  # $WORKTREES_CLI names it, and the completion tests call it by name from
  # PATH, as an interactive shell would.
  doInstallCheck = true;
  nativeInstallCheckInputs = [
    jjx
    jujutsu
    pkgs.fish
    pkgs.git
    pkgs.python3
    pkgs.zsh
  ];
  installCheckPhase = ''
    runHook preInstallCheck
    export WORKTREES_CLI="$out/bin/worktrees"
    export PATH="$out/bin:$PATH"
    # From the package root, so the tests import as the `tests` package and
    # share its `support` module.
    python3 -m unittest discover -s tests -t .
    runHook postInstallCheck
  '';

  meta = {
    description = "Reusable jj worktrees of registered repositories, each opened in terminal app sessions and spaces";
    mainProgram = "worktrees";
  };
}
