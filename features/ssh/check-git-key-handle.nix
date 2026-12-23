# The shell text of the `checkGitKeyHandle` activation step: exits 1, with a
# message through Home Manager's `errorEcho`, unless the git key's handle at
# the path `gitKeyHandle` and the `.pub` beside it are both files. It is a
# function so the `ssh-check-git-key-handle` check runs the same text.
{ lib, gitKeyHandle }:
''
  if [[ ! -f ${lib.escapeShellArg gitKeyHandle} || ! -f ${lib.escapeShellArg "${gitKeyHandle}.pub"} ]]; then
    errorEcho "No Secure Enclave git key handle at ${gitKeyHandle}, or no .pub beside it; nothing was changed. Run bootstrap/secure-enclave-keys.sh, add the key on GitHub, then switch again (see docs/ssh.md)."
    exit 1
  fi
''
