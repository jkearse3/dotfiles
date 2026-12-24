{
  git,
  mkGoCli,
}:
mkGoCli {
  name = "commit-message";
  description = "Format and validate commit descriptions";
  checkInputs = [ git ];
}
