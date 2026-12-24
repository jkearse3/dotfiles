{
  go-git,
  jujutsu,
  mkGoCli,
}:
mkGoCli {
  name = "agent-store";
  description = "Locate and prepare a repository's ignored .agent state directories and reserve dated entries in them";
  goLibraries = [ go-git ];
  # The store must be resolved with the same Git and jj the user runs against the
  # repository.
  pinRuntimeInputs = false;
  checkInputs = [ jujutsu ];

  installCheck = ''
    mkdir user
    printf '#!/bin/sh\ntouch "%s"\nexit 1\n' "$PWD/asked" > user/git
    chmod +x user/git

    PATH="$PWD/user:$PATH" agent-store root --workspace "$PWD" || true
    if ! test -e asked; then
      echo "agent-store ran a git that is not the first on PATH" >&2
      exit 1
    fi
  '';
}
