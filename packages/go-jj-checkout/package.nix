{
  go-git,
  go-jj,
  mkGoLibrary,
}:
mkGoLibrary {
  name = "go-jj-checkout";
  description = "Check colocated Git and jj workspaces";
  goLibraries = [
    go-git
    go-jj
  ];
}
