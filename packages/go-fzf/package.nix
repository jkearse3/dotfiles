{ fzf, mkGoLibrary }:
mkGoLibrary {
  name = "go-fzf";
  description = "Have the user pick from a list in fzf from a Go CLI";
  runtimeInputs = [ fzf ];
}
