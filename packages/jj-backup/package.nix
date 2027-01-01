{
  go-git,
  go-jj,
  mkGoCli,
}:
mkGoCli {
  name = "jj-backup";
  description = "Keep an independent copy of a remote jj bookmark";
  goLibraries = [ go-jj ];
  checkLibraries = [ go-git ];
}
