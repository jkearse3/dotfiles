{ git, mkGoLibrary }:
mkGoLibrary {
  name = "go-git";
  description = "Run Git and tell worktrees apart from a Go CLI";
  runtimeInputs = [ git ];
}
