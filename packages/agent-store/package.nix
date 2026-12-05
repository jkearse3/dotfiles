{
  git,
  jujutsu,
  pkgs,
}:
let
  inherit (pkgs) lib;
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

  # Git and jj are not wrapped in: the store must be resolved with the same VCS
  # tools the user runs against the repository.

  # The suite builds real Git and jj repositories; jj reads and writes state
  # under HOME, which the build sandbox leaves unwritable.
  nativeCheckInputs = [
    git
    jujutsu
    pkgs.python3Packages.unittestCheckHook
  ];
  unittestFlags = [
    "-s"
    "tests"
  ];
  preCheck = ''
    export HOME="$TMPDIR/home"
    mkdir -p "$HOME"
    export AGENT_STORE_PROGRAM="$out/bin/agent-store"
  '';
  pythonImportsCheck = [ "agent_store" ];

  meta = {
    inherit (project) description;
    license = lib.licenses.mit;
    mainProgram = "agent-store";
  };
}
