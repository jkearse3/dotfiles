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
  # jjtest makes its repositories with Git.
  checkLibraries = [ go-git ];
}
