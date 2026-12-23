{
  go-git,
  mkGoCli,
}:
mkGoCli {
  name = "worktree-include";
  description = "Copy the gitignored files a .worktreeinclude selects into a linked worktree";
  goLibraries = [ go-git ];
}
