{
  go-realpath,
  lsof,
  mkGoCli,
}:
mkGoCli {
  name = "scratch-sweep";
  description = "Report and remove idle build output left in temporary directories";
  goLibraries = [ go-realpath ];
  # The program reads its output, and macOS comes with another build of it. `ps` is
  # the one of macOS, which prints the path each process was started with.
  runtimeInputs = [ lsof ];

  # This other lsof fails, which the report would say. A build may not run ps, so the
  # report cannot say more than that.
  installCheck = ''
    mkdir other target
    printf '#!/bin/sh\nexit 1\n' > other/lsof
    chmod +x other/lsof
    printf 'Signature: 8a477f597d28d172789f06886806bc55\n# created by cargo\n' > target/CACHEDIR.TAG
    touch target/.rustc_info.json

    PATH="$PWD/other:$PATH" scratch-sweep report target | tee report
    grep "/target (cargo, " report
    if grep "lsof" report; then
      echo "scratch-sweep ran an lsof that is not the pinned one" >&2
      exit 1
    fi
  '';
}
