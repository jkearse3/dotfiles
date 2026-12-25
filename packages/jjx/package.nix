{
  codex-worktree,
  commit-message,
  direnv-worktree,
  go-fzf,
  go-git,
  go-jj,
  go-realpath,
  go-shell,
  mkGoCli,
  worktree-include,
}:
mkGoCli {
  name = "jjx";
  description = "Additional commands for Jujutsu workflows";
  goLibraries = [
    go-fzf
    go-git
    go-jj
    go-realpath
    go-shell
  ];
  runtimeInputs = [
    codex-worktree
    commit-message
    direnv-worktree
    worktree-include
  ];

  # The programs of the caller fail.
  installCheck = ''
    export HOME="$PWD/home"
    mkdir other "$HOME"
    for program in codex-worktree commit-message direnv-worktree fzf git jj worktree-include; do
      printf '#!/bin/sh\nexit 1\n' > "other/$program"
      chmod +x "other/$program"
    done
    jj git init --colocate repo
    cd repo
    jj describe -m $'subject\n\ntwo\nlines'
    export PATH="$NIX_BUILD_TOP/$sourceRoot/other:$PATH"

    test "$(jjx worktree select)" = "$PWD"
    test "$(jjx description format)" = "reformatted description of @"
    test "$(jjx workspace add ../side)" = "''${PWD%/*}/side"
  '';
}
