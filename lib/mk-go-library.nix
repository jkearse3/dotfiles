# Builds and tests the Go package in `packages/<name>/`, a folder of the
# repository's one Go module, so that its other Go packages can import
# `github.com/jkearse3/dotfiles/packages/<name>`. The build runs every Go test in
# that folder, including its subfolders. mkGoCli builds on this.
#
# - `goLibraries` are the packages built by this that its code imports. One left
#   out fails the build, unless another of them uses it, and one whose tests fail
#   stops it.
# - `runtimeInputs` are the programs its code runs. They are on PATH in its tests
#   and for every CLI that uses it, unless the CLI sets `pinRuntimeInputs = false`.
# - `checkInputs` are the programs only its tests run.
#
# A build sees only its own Go files and those of its `goLibraries`, so editing
# one package never rebuilds another that does not use it.
{
  buildGoModule,
  go-modules,
  lib,
}:
{
  name,
  description,
  goLibraries ? [ ],
  runtimeInputs ? [ ],
  checkInputs ? [ ],
}:
let
  goFiles = lib.fileset.unions (
    [ (lib.fileset.fileFilter (file: file.hasExt "go") (../packages + "/${name}")) ]
    ++ map (library: library.goFiles) goLibraries
  );
  allRuntimeInputs = lib.unique (
    runtimeInputs ++ lib.concatMap (library: library.runtimeInputs) goLibraries
  );
in
(buildGoModule {
  pname = name;
  version = "0.0.0";

  src = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../go.mod
      ../go.sum
      goFiles
    ];
  };
  subPackages = [ "packages/${name}/..." ];
  proxyVendor = true;
  vendorHash = go-modules.outputHash;

  nativeBuildInputs = goLibraries;
  nativeCheckInputs = allRuntimeInputs ++ checkInputs;

  passthru = {
    inherit goFiles;
    runtimeInputs = allRuntimeInputs;
  };
  meta = { inherit description; };
}).overrideAttrs
  { goModules = go-modules; }
