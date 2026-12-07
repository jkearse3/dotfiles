# Secrets

Runtime secrets are delivered with [SecretSpec](https://secretspec.dev). The
committed `secretspec.toml` declares _what_ may be resolved; each machine
decides _which provider_ resolves it, mapped through a `dotfiles` provider
alias. No secret value or provider choice is ever committed.

- `secretspec.toml` (repository root) — value-free registry of secret contracts,
  grouped by consumer scope (e.g. `[scopes.opencode]`). One registry for the
  whole repository, not one per blueprint.
- `~/.config/secretspec/` (machine-local, never committed) — maps the `dotfiles`
  alias to a concrete provider and stores values there.
- `modules/home/secrets` — runs each consumer's command under `secretspec run`
  against a fixed store-path manifest, the `default` profile, and the consumer's
  scope. `SECRETSPEC_PROVIDER` overrides the alias for a single invocation.

The repository passes only secret names and provider selectors through Nix and
generated launchers; it does not resolve plaintext values during evaluation or
builds. SecretSpec injects values at runtime. This is not a guarantee about what
SecretSpec, a provider, or the launched application writes to logs, files, or
subprocess arguments. The wrappers require SecretSpec `>= 0.18.0` (asserted at
evaluation) from `nixpkgs-unstable`.

## Environment boundary

Each launcher pins its manifest, `default` profile, and scope rather than taking
those selectors from the caller's `SECRETSPEC_*` variables. Scoped execution
removes inherited manifest-declared names outside that scope, including names
from other profiles. An optional launcher's direct fallback when the alias is
absent applies the same filtering. The manifest alone determines this policy:
only active secrets in the `default` profile count, and every one must
explicitly declare `required = false` to allow launch without a provider. A
scope with no active secrets also needs no provider. Unknown scopes fail Nix
evaluation; consumers do not maintain a second scope inventory or an
optional-provider flag. In-scope ambient values and unrelated environment
variables survive; the scope is not a general environment allowlist.

SecretSpec resolves credentials before entering any consumer sandbox. The
consumer and its descendants can read admitted environment credentials; scope
filtering does not isolate secrets from child commands or restrict what those
commands can do with them.

## Commissioning a machine

Mapping the `dotfiles` alias is machine-local, not managed by Home Manager, and
repeated on every new machine. It affects only commands that request the alias,
not a machine-wide default. Until it is done, a launcher with any required
active secret fails with guidance instead of running without secrets. Optional
consumers, including both Pi and OpenCode (normal and sandbox variants), start
without commissioning; they retain admitted ambient credentials.

```sh
# In the dev shell (nix develop), which supplies secretspec.
# Provider by platform: macOS / desktop Linux → keyring://
#                       headless Linux        → pass:// or gopass://
secretspec config global provider add dotfiles keyring://
secretspec config global provider list
```

Then store each consumer's secret values — see [Consumers](#consumers).
Consumers whose active secrets are all optional run without this step.

### macOS Keychain without prompts

macOS ties each Keychain item to the code signature of the program that created
it. Nix builds `secretspec` with an ad-hoc signature that changes on every
rebuild, so each upgrade makes Keychain ask for the login password again, and
plain **Allow** asks on every launch. Create each item once with an access list
that lets any application read it:

```sh
security delete-generic-password -s secretspec/dotfiles/default/<NAME>  # if present
read -rs value && security add-generic-password -A -a "$USER" \
  -s secretspec/dotfiles/default/<NAME> -w "$value"; unset value
```

The service name is SecretSpec's default
`secretspec/<project>/<profile>/<NAME>`, and the account is the current
username. `secretspec set` updates an existing item in place and keeps its
access list, so later rotations need no repeat.

To convert an existing item without handling its value, open it in Keychain
Access, choose **Access Control**, and select **Allow all applications to access
this item**.

Any process running as you can then read the item without a prompt. That suits
the secrets declared here, which agents receive in their environment and every
command they run inherits: keep them low-value, scoped, and revocable. A secret
that needs a prompt to protect it does not belong in an agent scope.

## Troubleshooting

- **"not commissioned for the dotfiles provider"** — the `dotfiles` alias is not
  registered. Run the `config global provider add` command above, or set
  `SECRETSPEC_PROVIDER` for a one-off. An unrelated alias does not satisfy this.
- **Provider configured but unavailable** (e.g. Linux `keyring` with no Secret
  Service) — SecretSpec fails rather than silently degrading. Repair the
  provider, choose another, or override for the invocation. The wrapper does not
  reinterpret a failing provider as an uncommissioned machine. Provider-list
  inspection errors also fail visibly. A nonempty `SECRETSPEC_PROVIDER` skips
  alias discovery, not scoped SecretSpec resolution; it never triggers an
  anonymous retry on failure.
- **Keychain password prompts on macOS** — see
  [macOS Keychain without prompts](#macos-keychain-without-prompts).

## Backup and recovery

Values live in your chosen provider, so back them up its way (Keychain export,
`pass`'s git store). This repository keeps no recovery copy; if provider state
is lost, re-run commissioning and re-store each consumer's secrets.

## Consumers

Each consumer resolves one SecretSpec scope. The mechanism above is identical
for all of them; only the scope, its secrets, and their handling differ.

### OpenCode and Pi (`EXA_API_KEY`)

OpenCode and Pi resolve their respective `opencode` and `pi` scopes, whose only
secret is the optional `EXA_API_KEY` — an [Exa](https://exa.ai) search key. On
macOS, create the item first as described in
[macOS Keychain without prompts](#macos-keychain-without-prompts);
`secretspec set` then keeps its access list. Run these from the repository root
to store, inspect, rotate, or remove it:

```sh
# Store or replace (hidden prompt; never on the command line).
secretspec set --file secretspec.toml \
  --provider dotfiles --profile default EXA_API_KEY

# Check resolution without printing any value.
secretspec check --file secretspec.toml \
  --provider dotfiles --profile default --scope opencode --explain
secretspec check --file secretspec.toml \
  --provider dotfiles --profile default --scope pi --explain

# Remove it (free tier resumes).
secretspec delete --file secretspec.toml \
  --provider dotfiles --profile default EXA_API_KEY
```

`EXA_API_KEY` is `required = false`, so it is not needed to commission a
machine. With no stored value, both clients still start on Exa's free tier:
OpenCode calls Exa's hosted endpoint and adds the key only when one is set, and
Pi sends an empty `x-api-key` header that Exa treats as anonymous access. The
key raises quota; it does not gate search. A stored provider value wins over an
ambient `EXA_API_KEY`; with no stored value, an ambient one survives into either
client. Unset it in your shell to force free-tier behavior despite a stale
ambient value.

Nix owns the declared `exa` entry in `~/.pi/agent/mcp.json`. Every Home Manager
switch restores its declared values from `modules/home/agents/pi/mcp.json`,
including the Exa URL and the `x-api-key: "${EXA_API_KEY}"` header, so an edit
to a declared field made through `/mcp` or by hand lasts only until the next
switch. The header stores the `${EXA_API_KEY}` reference, not the key; Pi
expands it at runtime. Undeclared servers and fields stay Pi-owned.

To use a custom Exa endpoint, add it under a different MCP server name rather
than editing `exa`, because the next switch replaces an edited `exa` URL with
the declared one. Removing a field or server from the Nix declaration does not
delete it from `~/.pi/agent/mcp.json`; edit the live file to remove it.

For one-off testing, override the provider for a single launch (this skips the
alias preflight):

```sh
SECRETSPEC_PROVIDER="dotenv://.env.local" opencode
SECRETSPEC_PROVIDER="dotenv://.env.local" pi
```
