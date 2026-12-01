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
  # The name, version, and description are pyproject.toml's, so they are
  # stated once.
  inherit (lib.importTOML ./pyproject.toml) project;
in
pkgs.python3Packages.buildPythonApplication {
  pname = project.name;
  inherit (project) version;
  pyproject = true;

  src = lib.fileset.toSource {
    root = ./.;
    fileset = lib.fileset.unions [
      ./pyproject.toml
      ./src
      ./tests
    ];
  };

  build-system = [ pkgs.python3Packages.setuptools ];
  dependencies = [ pkgs.python3Packages.argcomplete ];
  nativeBuildInputs = [
    pkgs.installShellFiles
    pkgs.makeWrapper
    # register-python-argcomplete, which writes the completion scripts.
    pkgs.python3Packages.argcomplete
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

  # Python packages run their checks after fixup, so the tests drive the
  # installed, wrapped worktrees: $WORKTREES_CLI names it, and the completion
  # tests call it by name from PATH, as an interactive shell would.
  nativeCheckInputs = [
    jjx
    jujutsu
    pkgs.fish
    pkgs.git
    pkgs.python3Packages.unittestCheckHook
    pkgs.zsh
  ];
  # From the package root, so the tests import as the `tests` package and
  # share its `support` module.
  unittestFlags = [
    "-s"
    "tests"
    "-t"
    "."
  ];
  preCheck = ''
    export WORKTREES_CLI="$out/bin/worktrees"
    export PATH="$out/bin:$PATH"
  '';
  pythonImportsCheck = [ "worktrees" ];

  meta = {
    inherit (project) description;
    mainProgram = "worktrees";
  };
}
