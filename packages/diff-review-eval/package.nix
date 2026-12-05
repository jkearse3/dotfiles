{
  argparse-completions,
  commit-message,
  jujutsu,
  pkgs,
  # The flake revision the package is built from, shown in each run's record.
  revision,
}:
let
  inherit (pkgs) lib;
  # The name, version, and description are pyproject.toml's, so they are
  # stated once.
  inherit (lib.importTOML ./pyproject.toml) project;
  tools = [
    commit-message
    jujutsu
    pkgs.git
  ];

  # The program and its tests, independent of the flake revision, so a new
  # commit does not rerun the tests.
  program = pkgs.python3Packages.buildPythonApplication {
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

    # Static scripts generated from diff-review-eval's own parser.
    postInstall = ''
      argparse-completions diff_review_eval.cli:completion_parser \
        --name diff-review-eval --out completions --path src
      installShellCompletion --cmd diff-review-eval \
        --fish completions/diff-review-eval.fish \
        --zsh completions/_diff-review-eval
    '';

    postFixup = ''
      wrapProgram "$out/bin/diff-review-eval" \
        --prefix PATH : "${lib.makeBinPath tools}"
    '';

    # Python packages run their checks after fixup, so the tests drive the
    # installed, wrapped program, which $DIFF_REVIEW_EVAL_CLI names.
    nativeCheckInputs = tools ++ [
      # argparse_completions.testing, which the completion tests drive the
      # shells with.
      argparse-completions
      pkgs.fish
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
      export DIFF_REVIEW_EVAL_CLI="$out/bin/diff-review-eval"
    '';
    pythonImportsCheck = [ "diff_review_eval" ];

    meta.mainProgram = "diff-review-eval";
  };
in
pkgs.runCommand "${project.name}-${project.version}"
  {
    nativeBuildInputs = [ pkgs.makeWrapper ];
    meta = {
      inherit (project) description;
      mainProgram = "diff-review-eval";
    };
  }
  ''
    makeWrapper ${lib.getExe program} "$out/bin/diff-review-eval" \
      --set DIFF_REVIEW_EVAL_REVISION ${lib.escapeShellArg revision}
    # The program's completions, so a profile installing this finds them.
    mkdir -p "$out/share"
    ln -s ${program}/share/fish ${program}/share/zsh "$out/share/"
  ''
