{
  commit-message,
  go-fzf,
  go-git,
  go-jj,
  go-jj-checkout,
  go-realpath,
  go-shell,
  mkGoCli,
}:
mkGoCli {
  name = "jjx";
  description = "Additional commands for Jujutsu workflows";
  goLibraries = [
    go-fzf
    go-git
    go-jj
    go-jj-checkout
    go-realpath
    go-shell
  ];
  runtimeInputs = [
    commit-message
  ];

  # The programs of the caller fail.
  installCheck = ''
    export HOME="$PWD/home"
    mkdir other "$HOME"
    for program in commit-message fzf git jj; do
      printf '#!/bin/sh\nexit 1\n' > "other/$program"
      chmod +x "other/$program"
    done
    jj git init --colocate repo
    cd repo
    jj describe -m $'subject\n\ntwo\nlines'
    jj bookmark create fixture -r @
    export PATH="$NIX_BUILD_TOP/$sourceRoot/other:$PATH"

    test "$(jjx ensure)" = "$PWD"
    test "$(FZF_DEFAULT_OPTS=--filter=fixture jjx bookmark select)" = fixture
    test "$(jjx description format)" = "reformatted description of @"
  '';
}
