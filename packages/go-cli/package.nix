{
  fish,
  mkGoLibrary,
  zsh,
}:
mkGoLibrary {
  name = "go-cli";
  description = "Run a Cobra command the way every Go CLI of this repository behaves";
  checkInputs = [
    fish
    zsh
  ];
}
