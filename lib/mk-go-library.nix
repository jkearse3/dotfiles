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
# - `checkLibraries` are such packages whose `runtimeInputs` are on PATH in its tests
#   alone. They are those that only its tests import, and any that one of its
#   subpackages imports but most CLIs that use it should not get. A CLI that imports
#   such a subpackage names them in its own `goLibraries`, which no build checks.
# - `checkInputs` are the programs only its tests run.
#
# A build sees only the folders of the package and of these libraries, without their
# recipe and README.md, so editing one package never rebuilds another that does not
# use it. Go code can embed the other files of its folder.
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
  checkLibraries ? [ ],
  checkInputs ? [ ],
}:
let
  folder = ../packages + "/${name}";
  goSources = lib.fileset.unions (
    [
      (lib.fileset.difference folder (
        lib.fileset.unions [
          (folder + "/package.nix")
          (lib.fileset.maybeMissing (folder + "/README.md"))
        ]
      ))
    ]
    ++ map (library: library.goSources) (goLibraries ++ checkLibraries)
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
      goSources
    ];
  };
  subPackages = [ "packages/${name}/..." ];
  proxyVendor = true;
  vendorHash = go-modules.outputHash;

  nativeBuildInputs = goLibraries ++ checkLibraries;
  nativeCheckInputs =
    allRuntimeInputs ++ lib.concatMap (library: library.runtimeInputs) checkLibraries ++ checkInputs;

  passthru = {
    inherit goSources;
    runtimeInputs = allRuntimeInputs;
  };
  meta = { inherit description; };
}).overrideAttrs
  { goModules = go-modules; }
