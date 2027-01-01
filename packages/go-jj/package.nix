{
  go-git,
  go-realpath,
  jujutsu,
  mkGoLibrary,
}:
mkGoLibrary {
  name = "go-jj";
  description = "Run jj and find the workspaces of a repository from a Go CLI";
  goLibraries = [ go-realpath ];
  runtimeInputs = [ jujutsu ];
  # jjtest makes its repositories with Git. colocation runs it too, but in
  # goLibraries this would put the pinned Git on PATH for every CLI that uses go-jj,
  # ahead of the Git wrapper that keeps agents from pushing. A CLI that imports
  # colocation has to name go-git in its own goLibraries.
  checkLibraries = [ go-git ];
}
