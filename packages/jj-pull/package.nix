{
  go-git,
  go-jj,
  mkGoCli,
}:
mkGoCli {
  name = "jj-pull";
  description = "Fetch and rebase unpublished changes onto their upstream";
  goLibraries = [ go-jj ];
  checkLibraries = [ go-git ];
}
