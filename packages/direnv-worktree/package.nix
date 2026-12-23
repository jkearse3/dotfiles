{
  coreutils,
  direnv,
  go-git,
  mkGoCli,
}:
mkGoCli {
  name = "direnv-worktree";
  description = "Prepare direnv in new linked Git worktrees of repositories that opt in";
  goLibraries = [ go-git ];
  runtimeInputs = [
    # `true`, which direnv runs to evaluate an environment.
    coreutils
    direnv
  ];

  # Which .envrc may run is direnv's decision, so another direnv that comes first
  # on PATH must not take the place of the pinned one. This one would allow all.
  installCheck = ''
    mkdir other
    printf '#!/bin/sh\n' > other/direnv
    chmod +x other/direnv
    git init -q repository
    touch repository/.envrc

    cd repository
    export HOME="$PWD"
    if PATH="$PWD/../other:$PATH" direnv-worktree enable 2> errors; then
      echo "direnv-worktree ran a direnv that is not the pinned one" >&2
      exit 1
    fi
    grep "is not authorized" errors
  '';
}
