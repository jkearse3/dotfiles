{
  agent-store,
  curl,
  go-fzf,
  go-git,
  go-realpath,
  mermaid-cli,
  mkGoCli,
  nodejs,
  runCommand,
}:
let
  # Only the script for the browser: mermaid-cli itself would bring Node and a
  # browser along.
  mermaid = runCommand "mermaid.min.js" { } ''
    cp ${mermaid-cli}/lib/node_modules/@mermaid-js/mermaid-cli/node_modules/mermaid/dist/mermaid.min.js "$out"
  '';
in
mkGoCli {
  name = "margin";
  description = "Open a local Markdown file as a rendered page, with its diagrams and attachments, and comment on it";
  goLibraries = [
    go-fzf
    go-realpath
  ];
  runtimeInputs = [ agent-store ];
  checkLibraries = [ go-git ];
  # Node runs the page's anchor.js.
  checkInputs = [
    curl
    nodejs
  ];
  variables.mermaidPath = mermaid;

  # The other agent-store fails, which `margin prompt` would report.
  installCheck = ''
    export XDG_STATE_HOME="$PWD/state"
    mkdir other
    printf '#!/bin/sh\nexit 1\n' > other/agent-store
    chmod +x other/agent-store
    echo '# Plan' > plan.md
    git init -q .
    PATH="$PWD/other:$PATH" margin prompt plan.md

    url="$(margin serve plan.md)"
    curl --fail --silent "$url" | grep '<title>Plan</title>'
    curl --fail --silent "''${url%/*/*}/-/mermaid.min.js" | cmp - ${mermaid}
    margin stop --force
  '';
}
