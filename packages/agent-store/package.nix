{
  git,
  jujutsu,
  pkgs,
}:

pkgs.stdenvNoCC.mkDerivation {
  pname = "agent-store";
  version = "0-unstable";

  src = ./.;

  nativeBuildInputs = [ pkgs.python3Minimal ];

  dontConfigure = true;
  dontBuild = true;

  # Git and jj are not wrapped in: the store must be resolved with the same VCS
  # tools the user runs against the repository.
  installPhase = ''
    runHook preInstall

    install -Dm755 agent-store.py "$out/bin/agent-store"
    patchShebangs "$out/bin/agent-store"

    runHook postInstall
  '';

  # The suite builds real Git and jj repositories; jj reads and writes state
  # under HOME, which the build sandbox leaves unwritable.
  doInstallCheck = true;
  nativeInstallCheckInputs = [
    git
    jujutsu
    pkgs.python3Minimal
  ];
  installCheckPhase = ''
    runHook preInstallCheck

    export HOME="$TMPDIR/home"
    mkdir -p "$HOME"
    AGENT_STORE_PROGRAM="$out/bin/agent-store" \
      python3 -B -m unittest discover -s tests -p 'test_*.py'

    runHook postInstallCheck
  '';

  meta = {
    description = "Locate and prepare a repository's ignored .agent state directories and reserve dated entries in them";
    license = pkgs.lib.licenses.mit;
    mainProgram = "agent-store";
  };
}
