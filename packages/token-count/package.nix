{ argparse-completions, pkgs }:

let
  inherit (pkgs) lib;
  inherit (lib.importTOML ./pyproject.toml) project;
  encodingData = pkgs.fetchurl {
    url = "https://openaipublic.blob.core.windows.net/encodings/o200k_base.tiktoken";
    hash = "sha256-RGqVOMtsNI41FhINfAiwn1fDZJXirP/+WaW/iwz7Gi0=";
  };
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
  dependencies = [ pkgs.python3Packages.tiktoken ];
  nativeBuildInputs = [
    argparse-completions
    pkgs.installShellFiles
    pkgs.makeWrapper
  ];

  # Static scripts generated from token-count's own parser.
  postInstall = ''
    install -Dm644 ${encodingData} \
      "$out/share/token-count/tiktoken/fb374d419588a4632f3f557e76b4b70aebbca790"
    argparse-completions token_count.cli:completion_parser \
      --name token-count --out completions --path src
    installShellCompletion --cmd token-count \
      --fish completions/token-count.fish --zsh completions/_token-count
  '';

  postFixup = ''
    wrapProgram "$out/bin/token-count" \
      --set TIKTOKEN_CACHE_DIR "$out/share/token-count/tiktoken"
  '';

  # Python packages run their checks after fixup, so the tests drive the
  # installed, wrapped program.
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
    for test_case in stdin-equivalence multiple-inputs json-output error-cases; do
      ${pkgs.bash}/bin/bash tests/test.sh "$out/bin/token-count" "$test_case"
    done
    "$out/bin/token-count" --help | grep -Fq o200k_base
  '';
  pythonImportsCheck = [ "token_count" ];

  meta = {
    inherit (project) description;
    license = lib.licenses.mit;
    mainProgram = "token-count";
  };
}
