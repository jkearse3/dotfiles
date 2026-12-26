_final: prev: {
  # Upstream's integration tests try to grant /nix. In a Nix build that
  # overlaps nono's protected state under the build directory. Keep this
  # exception local to the launchers and checks that need it.
  nono-without-tests = prev.nono.overrideAttrs (_: {
    doCheck = false;
  });
}
