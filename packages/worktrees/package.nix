{
  fzf,
  go-git,
  go-lsof,
  go-realpath,
  go-shell,
  jjx,
  jujutsu,
  mkGoCli,
}:
(mkGoCli {
  name = "worktrees";
  description = "Reusable jj worktrees of registered repositories, each opened in terminal app sessions";
  goLibraries = [
    go-lsof
    go-realpath
    go-shell
  ];
  # Rex installs itself outside of Nix, so `rex` is the one of the caller.
  runtimeInputs = [
    fzf
    jjx
    jujutsu
  ];
  checkLibraries = [ go-git ];

  # The other programs fail, for which `reset` would print nothing: from fzf, their
  # status means that the user picked nothing. The real one picks the only worktree.
  installCheck = ''
    export HOME="$PWD/home"
    mkdir other "$HOME"
    for program in fzf jj jjx lsof; do
      printf '#!/bin/sh\nexit 1\n' > "other/$program"
      chmod +x "other/$program"
    done
    jj git init repo
    cd repo
    export PATH="$NIX_BUILD_TOP/$sourceRoot/other:$PATH"

    worktrees new a1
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
