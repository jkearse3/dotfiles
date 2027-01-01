{
  go-git,
  go-jj,
  mkGoCli,
}:
mkGoCli {
  name = "jjx";
  description = "Additional commands for Jujutsu workflows";
  goLibraries = [ go-jj ];
  checkLibraries = [ go-git ];
}
