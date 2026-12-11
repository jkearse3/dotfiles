# Version control: Git, jj, gh, lazygit, commit signing with the Secure Enclave
# key, the commit-message tool, worktrees, and the identity policy that picks
# the commit identity per repository.
{
  requires = [ "ssh" ];
  homeManager = ./home-manager.nix;
  checks = ./checks.nix;
}
