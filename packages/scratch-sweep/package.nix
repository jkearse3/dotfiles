{
  argparse-completions,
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
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # Static scripts generated from scratch-sweep's own parser.
  postInstall = ''
    argparse-completions scratch_sweep.cli:completion_parser \
      --name scratch-sweep --out completions --path src
    installShellCompletion --cmd scratch-sweep \
      --fish completions/scratch-sweep.fish --zsh completions/_scratch-sweep
  '';

  # `lsof` is pinned because the program parses its output format and macOS
  # ships a different build. `ps` is the system one, which prints the path
  # each process was executed with on macOS.
  postFixup = ''
    wrapProgram "$out/bin/scratch-sweep" \
      --prefix PATH : ${lib.makeBinPath [ pkgs.lsof ]}
  '';

  # Python packages run their checks after fixup, so preCheck runs the
  # installed, wrapped program and the completion tests read the scripts
  # installed beside it; the unit tests call the program's code in-process.
  nativeCheckInputs = [
    # argparse_completions.testing, which the completion tests drive the
    # shells with.
    argparse-completions
    pkgs.fish
    pkgs.python3Packages.unittestCheckHook
    pkgs.zsh
  ];
  unittestFlags = [
    "-s"
    "tests"
  ];
  preCheck = ''
    export PATH="$out/bin:$PATH"
    "$out/bin/scratch-sweep" --help >/dev/null
  '';
  pythonImportsCheck = [ "scratch_sweep" ];

  meta = {
    inherit (project) description;
    mainProgram = "scratch-sweep";
  };
}
