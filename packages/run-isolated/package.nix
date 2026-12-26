{
  go-realpath,
  mkGoCli,
  nono,
}:
mkGoCli {
  name = "run-isolated";
  description = "Run a foreground check in disposable state under nono";
  goLibraries = [ go-realpath ];
  runtimeInputs = [ nono ];

  # A Nix build may itself be sandboxed. Either way, a PATH override must
  # never receive the command in place of the real sandbox.
  installCheck = ''
    mkdir other
    printf '#!/bin/sh\ntouch "%s"\n' "$PWD/unconfined" > other/nono
    chmod +x other/nono
    PATH="$PWD/other:$PATH" run-isolated -- /bin/sh -c 'exit 0' || true
    test ! -e unconfined
  '';
}
