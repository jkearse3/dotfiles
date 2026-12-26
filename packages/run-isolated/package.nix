{
  go-realpath,
  lib,
  mkGoCli,
  nono,
}:
mkGoCli {
  name = "run-isolated";
  description = "Run a foreground check in disposable state under nono";
  goLibraries = [ go-realpath ];
  runtimeInputs = [ nono ];
  # Pin the launcher without changing the PATH inherited by the check.
  pinRuntimeInputs = false;
  variables.nonoPath = lib.getExe nono;

  # A Nix build may itself be sandboxed. Either way, a PATH override must
  # never receive the command in place of the real sandbox.
  installCheck = ''
    mkdir other
    printf '#!/bin/sh\ntouch "%s"\n' "$PWD/unconfined" > other/nono
    chmod +x other/nono
    PATH="$PWD/other:$PATH" run-isolated -- /bin/sh -c 'exit 0' || true
    test ! -e unconfined

    # With an empty caller PATH the launcher must stay invisible to command
    # lookup. This error precedes sandbox entry even in a sandboxed build.
    if output=$(PATH= "$out/bin/run-isolated" -- nono --version 2>&1) ||
      [[ "$output" != *'"nono": executable file not found in $PATH' ]]; then
      echo "Unexpected command lookup with empty PATH: $output" >&2
      exit 1
    fi
  '';
}
