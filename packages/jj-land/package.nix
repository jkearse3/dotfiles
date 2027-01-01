{
  go-git,
  go-jj,
  mkGoCli,
}:
mkGoCli {
  name = "jj-land";
  description = "Land a linear jj stack and clean up passed bookmarks";
  goLibraries = [ go-jj ];
  checkLibraries = [ go-git ];
}
