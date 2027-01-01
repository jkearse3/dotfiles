{
  codex-worktree,
  direnv-worktree,
  go-fzf,
  go-git,
  go-jj,
  go-jj-checkout,
  go-lsof,
  go-realpath,
  go-shell,
  mkGoCli,
  worktree-include,
}:
(mkGoCli {
  name = "worktrees";
  description = "Reusable jj worktrees of registered repositories, each opened in terminal app sessions";
  goLibraries = [
    go-fzf
    go-git
    go-jj
    go-jj-checkout
    go-lsof
    go-realpath
    go-shell
  ];
  # Rex installs itself outside of Nix, so `rex` is the one of the caller.
  runtimeInputs = [
    codex-worktree
    direnv-worktree
    worktree-include
  ];

  # The other programs fail, for which `reset` would print nothing: from fzf, their
  # status means that the user picked nothing. The real one picks the only worktree.
  installCheck = ''
    export HOME="$PWD/home"
    mkdir other "$HOME"
    for program in codex-worktree direnv-worktree fzf git jj jjx lsof worktree-include; do
      printf '#!/bin/sh\nexit 1\n' > "other/$program"
      chmod +x "other/$program"
    done
    jj git init repo
    cd repo
    export PATH="$NIX_BUILD_TOP/$sourceRoot/other:$PATH"

    test "$(worktrees add a1 --path ../side)" = "''${PWD%/*}/side"
    worktrees list --json | tee list.json
    grep '"process_error": null' list.json
    FZF_DEFAULT_OPTS=--select-1 worktrees reset --dry-run | grep 'Reset repo/a1: '
  '';
}).overrideAttrs
  (old: {
    postInstall = old.postInstall + ''
      install -Dm444 packages/worktrees/skills/worktrees/SKILL.md "$out/share/skills/worktrees/SKILL.md"
    '';
  })
