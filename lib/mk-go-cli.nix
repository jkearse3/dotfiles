# Builds the Go CLI `name`, whose main package is `packages/<name>/`, and
# installs the fish and zsh completion scripts the program prints. It prints them
# through go-cli, which every CLI runs its command with and which is therefore
# always one of its `goLibraries`. mk-go-library.nix describes those.
#
# - `runtimeInputs`, which mk-go-library.nix describes too, come first on the PATH
#   the CLI runs with. `pinRuntimeInputs = false` leaves PATH alone instead, for a
#   CLI that must run the same version of them as its user.
# - `checkLibraries` and `checkInputs` are what only its tests import and run.
# - `variables` sets string variables of its main package, such as the path of a
#   file it reads. They are empty in its Go tests, and Go ignores a name that the
#   package does not declare, so `installCheck` must show that each one works.
# - `installCheck` is a shell script that tests what only the finished program can
#   show, such as which `runtimeInputs` it runs. The program is on PATH.
{
  go-cli,
  installShellFiles,
  lib,
  makeBinaryWrapper,
  mkGoLibrary,
}:
{
  name,
  description,
  goLibraries ? [ ],
  runtimeInputs ? [ ],
  pinRuntimeInputs ? true,
  checkLibraries ? [ ],
  checkInputs ? [ ],
  variables ? { },
  installCheck ? "",
}:
let
  program = mkGoLibrary {
    inherit
      name
      description
      runtimeInputs
      checkLibraries
      checkInputs
      ;
    goLibraries = [ go-cli ] ++ goLibraries;
  };
in
program.overrideAttrs (old: {
  ldflags = old.ldflags ++ lib.mapAttrsToList (name: value: "-X main.${name}=${value}") variables;

  nativeBuildInputs = old.nativeBuildInputs ++ [
    installShellFiles
    makeBinaryWrapper
  ];
  postInstall = ''
    for shell in fish zsh; do
      "$out/bin/${name}" __completion "$shell" > "completion.$shell"
    done
    installShellCompletion --cmd ${name} --fish completion.fish --zsh completion.zsh
  '';
  postFixup = lib.optionalString (pinRuntimeInputs && program.runtimeInputs != [ ]) ''
    wrapProgram "$out/bin/${name}" \
      --prefix PATH : "${lib.makeBinPath program.runtimeInputs}"
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck
    # go-cli's tests complete with such scripts, but only this sees them installed.
    test -s "$out/share/fish/vendor_completions.d/${name}.fish"
    test -s "$out/share/zsh/site-functions/_${name}"

    export PATH="$out/bin:$PATH"
    ${installCheck}
    runHook postInstallCheck
  '';

  meta = old.meta // {
    mainProgram = name;
  };
})
