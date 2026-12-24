{
  go-git,
  mkGoCli,
}:
mkGoCli {
  name = "codex-worktree";
  description = "Sync Codex skill settings across Git worktrees";
  goLibraries = [ go-git ];
}
