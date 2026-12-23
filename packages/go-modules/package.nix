# The Go modules the root `go.mod` requires, downloaded once as the module proxy
# every Go CLI builds from. `modules.json` pins the download by hash, beside a
# fingerprint of the `go.mod` and `go.sum` it was computed from, so a dependency
# change without a new hash stops evaluation with the fix instead of failing
# later on a missing file. `update.sh` writes both.
{ buildGoModule, lib }:
let
  pin = lib.importJSON ./modules.json;
  requirementsSha256 = builtins.hashString "sha256" (
    builtins.readFile ../../go.mod + builtins.readFile ../../go.sum
  );
in
assert lib.assertMsg (
  requirementsSha256 == pin.requirementsSha256
) "go.mod or go.sum changed without its Nix hash; run packages/go-modules/update.sh";
(buildGoModule {
  pname = "go-modules";
  version = "0.0.0";
  src = lib.fileset.toSource {
    root = ../../.;
    fileset = lib.fileset.unions [
      ../../go.mod
      ../../go.sum
    ];
  };
  # Download what go.mod requires rather than what one CLI imports, so every CLI
  # shares this download.
  proxyVendor = true;
  inherit (pin) vendorHash;
}).goModules
