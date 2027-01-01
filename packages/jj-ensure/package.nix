{
  go-git,
  go-jj,
  go-jj-checkout,
  mkGoCli,
}:
mkGoCli {
  name = "jj-ensure";
  description = "Prepare and validate a Git checkout for jj";
  goLibraries = [
    go-git
    go-jj
    go-jj-checkout
  ];
  # The programs of the caller fail.
  installCheck = ''
    export HOME="$PWD/home"
    mkdir other "$HOME"
    for program in git jj; do
      printf '#!/bin/sh\nexit 1\n' > "other/$program"
      chmod +x "other/$program"
    done
    jj git init --colocate repo
    cd repo
    export PATH="$NIX_BUILD_TOP/$sourceRoot/other:$PATH"

    test "$(jj-ensure)" = "$PWD"
  '';
}
