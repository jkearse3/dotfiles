{
  go-realpath,
  lsof,
  mkGoLibrary,
}:
mkGoLibrary {
  name = "go-lsof";
  description = "List running processes and the files they have open from a Go CLI";
  # The code reads its output, and macOS comes with another build of it.
  runtimeInputs = [ lsof ];
  checkLibraries = [ go-realpath ];
}
