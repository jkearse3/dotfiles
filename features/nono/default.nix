# nono, the sandbox coding agents run in: its shared `coding-agents` profile and
# the `nono.mkWrapper` factory that wraps a command to run inside it.
{
  # It lets the sandbox read the SSH key handles.
  requires = [ "ssh" ];
  homeManager = ./home-manager.nix;
}
