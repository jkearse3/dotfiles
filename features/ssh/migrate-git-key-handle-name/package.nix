# The `migrate-git-key-handle-name` command the ssh module's git key handle
# check and rename activation steps run, built only after its fixture test
# passes against it.
{
  coreutils,
  lib,
  runCommandLocal,
  writeShellApplication,
}:
let
  migrate = writeShellApplication {
    name = "migrate-git-key-handle-name";
    runtimeInputs = [ coreutils ];
    text = builtins.readFile ./migrate.sh;
  };
in
runCommandLocal "migrate-git-key-handle-name-checked"
  { meta.mainProgram = "migrate-git-key-handle-name"; }
  ''
    bash ${./migrate-test.sh} ${lib.getExe migrate}
    ln -s ${migrate} "$out"
  ''
