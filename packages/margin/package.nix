{ argparse-completions, pkgs }:

let
  inherit (pkgs) lib;
  # The name, version, and description are pyproject.toml's, so they are
  # stated once.
  inherit (lib.importTOML ./pyproject.toml) project;
  # Only the browser bundle is copied: referencing it inside mermaid-cli would
  # keep that package's Node and headless browser in the closure.
  mermaidScript = "${pkgs.mermaid-cli}/lib/node_modules/@mermaid-js/mermaid-cli/node_modules/mermaid/dist/mermaid.min.js";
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
  dependencies = [
    pkgs.python3Packages.markdown-it-py
    pkgs.python3Packages.mdit-py-plugins
  ];
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # Static scripts generated from margin's own parser.
  postInstall = ''
    install -Dm644 ${mermaidScript} "$out/share/margin/mermaid.min.js"
    argparse-completions --out completions
    installShellCompletion --cmd margin \
      --fish completions/margin.fish --zsh completions/_margin
  '';

  postFixup = ''
    wrapProgram "$out/bin/margin" \
      --set MARGIN_MERMAID_JS "$out/share/margin/mermaid.min.js"
  '';

  # Python packages run their checks after fixup, so the tests drive the
  # installed, wrapped margin from PATH.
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
  '';
  pythonImportsCheck = [ "margin" ];

  meta = {
    inherit (project) description;
    mainProgram = "margin";
  };
}
