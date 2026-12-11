# Secrets: SecretSpec and the 1Password CLI, and the factory that wraps a
# command so it runs with one secret environment from the committed manifest.
# Consumers name a logical environment only; see docs/secrets.md.
{
  homeManager = ./home-manager.nix;
  checks = ./checks.nix;
}
