# SSH And Commit Signing

## Model

Each Mac reaches GitHub, signs commits, and logs in to other hosts with its own
keys, held in the Mac's Secure Enclave (see
[Secure Enclave Keys](#secure-enclave-keys)): `git` for GitHub SSH and commit
signing, `hosts` for SSH to every other host. The keys need no approval and
cannot be copied off the Mac. SSH consults no agent: each host gets exactly one
key, and there is no fallback, so a Mac without its keys cannot reach GitHub
over SSH, sign, or log in elsewhere until `bootstrap/secure-enclave-keys.sh` has
run.

One key both authenticates and signs for the GitHub account it is added to:

- As an authentication key, it lets the account fetch and push.
- As a signing key, it makes GitHub show commits it signed as `Verified` for
  that account.

Multiple author identities can share the key when they use the same GitHub
account, as the work identity does. The current configuration supports one
GitHub account.

The local interface is:

- `~/.ssh/id_ecdsa_sk_rk_git` and its `.pub`: the `git` key's handle and public
  key, used for GitHub.
- `~/.ssh/id_ecdsa_sk_rk_hosts` and its `.pub`: the `hosts` key's handle and
  public key, used for every other host.

Home Manager configures OpenSSH, Git, Jujutsu, and nono to use them. It sets no
`SSH_AUTH_SOCK`, so the variable is macOS's own agent, or a forwarded agent in a
session reached with `ssh -A`, and the SSH configuration ignores it.

## Provision A Machine

Give the Mac its Secure Enclave keys with `bootstrap/secure-enclave-keys.sh`
before the first Nix command that evaluates this flake, as
[Installation](installation.md#provision-github-ssh-access) describes. Nix needs
the `git` key to fetch `dotfiles-private` when it evaluates the flake.

To let the Mac log in to another machine, add its `hosts` key to that machine's
`~/.ssh/authorized_keys` as [Secure Enclave Keys](#secure-enclave-keys)
describes. Log in there as a normal user rather than root, and where the machine
is reached over Tailscale, consider limiting its SSH server to the tailnet, by
listening only on its Tailscale address or firewalling port 22, so nothing
outside the tailnet can reach it at all.

Home Manager owns `~/.ssh/config`. Before the first switch, move any unmanaged
file to `~/.ssh/config.before-home-manager`; abort rather than overwrite an
existing backup, and retain it until verification succeeds.

## Secure Enclave Keys

Each Mac has up to two keys, each created inside its Secure Enclave, so neither
can be copied off the Mac, and both sign without Touch ID or any approval, with
the screen locked too:

- `git` authenticates to GitHub and signs commits. Its handle is
  `~/.ssh/id_ecdsa_sk_rk_git`.
- `hosts` logs in to every other host. Its handle is
  `~/.ssh/id_ecdsa_sk_rk_hosts`.

Separate keys keep forge access and machine access apart: retiring either key
leaves the other working, and neither key is offered where the other belongs.

OpenSSH reaches each key through its handle, a small file that holds no private
key and is useless on any other Mac. The certificate macOS creates for a key
expires after a year, and the key keeps signing after that; whether its handle
can still be exported once the certificate has expired is untested, so keep the
handle files, which hold no secret.

The `hosts` key needs macOS 27 or later; the `git` key works on earlier releases
too. Those expose only one Secure Enclave key to OpenSSH: `ssh-keygen -K`
exports one, and the provider cannot sign with any other. On them the script
gives the Mac only its `git` key and says that the `hosts` key needs macOS 27,
and it refuses a Mac that already has a `hosts` identity, since the one key
those releases expose could then be `hosts` rather than `git`. Until the Mac
runs macOS 27, SSH to hosts other than GitHub has no key and fails.

`bootstrap/secure-enclave-keys.sh` gives a Mac its keys; it takes no arguments.
It needs only Nix: it runs `bootstrap/secure_enclave_keys.py` with the Python
that `flake.lock` pins, through `nix run --inputs-from`, which fetches nixpkgs
without evaluating the flake or fetching `dotfiles-private`, and the script runs
macOS's own `sc_auth` and `ssh-keygen`:

1. It creates whichever of the Secure Enclave identities labeled `git` and
   `hosts` the Mac lacks, only `git` before macOS 27, and reuses the ones it
   has.
2. With the screen unlocked, it exports the handle of each key whose handle is
   missing or stale, with the public key beside it.
3. It prints each public key with where it goes, and an
   `export GIT_SSH_COMMAND=…` line for installing before Home Manager configures
   SSH.

The user adds the `git` key at <https://github.com/settings/ssh/new> twice,
signed in to the GitHub account: once with key type `Authentication Key` and
once with `Signing Key`. GitHub lists a key only in the role it was added for,
so one key serves both roles only when it is added twice.

The user adds the `hosts` key to `~/.ssh/authorized_keys` on each machine this
Mac logs in to, as one line ending in a comment that names this Mac:

```text
sk-ecdsa-sha2-nistp256@openssh.com AAAA… hosts@personal-laptop
```

The key itself carries no comment, so the comment is what tells a reader which
Mac a line belongs to, and retiring a Mac means deleting the lines that name it.
A default OpenSSH server, on macOS or Linux, accepts the key as it is. The
script never contacts GitHub or any host.

A rerun reuses the keys. When every handle already matches its key, the script
only prints, so it also works with the screen locked or over SSH. It handles
only a Mac whose Secure Enclave identities are among `git` and `hosts`, one of
each at most; it refuses when `sc_auth list-ctk-identities` lists any other.

Nothing on the Mac carries a per-Mac name. Each identity's label and Common Name
are the same on every Mac. The user names the Mac where each key is added: in
each GitHub title, such as `Personal Laptop - Authentication`, and in each
`authorized_keys` comment. Nothing on the Mac reads those names, so renaming the
Mac or a title never involves the keys. The `git` key says "git" rather than
"GitHub" because it can authenticate and sign for any forge it is added on.
Another forge needs its own SSH host block naming the `git` handle, and the key
added there. Its host also joins the exclusions of the `* !github.com` block in
`modules/home/ssh/default.nix`, as in `* !github.com !gitlab.com`, because
`IdentityFile` adds up across matching blocks and the forge would otherwise be
offered the `hosts` key too.

The `git` key serves both of its roles because it is created without Touch ID,
which unattended work needs, so any process running as the user can use it; a
separate signing key would add setup without adding safety. The `hosts` key is
created without Touch ID for the same reason, so a session reached remotely can
log in onward. What both protect against is copying: no file on the Mac, backup,
or migration carries a private key.

An organization that enforces SAML single sign-on accepts the `git` key only
after it is authorized for that organization in
[GitHub's SSH key settings](https://github.com/settings/keys).

A nono sandbox started before a handle existed does not see it, because nono
skips grants for missing paths; restart the sandbox after running the script.

### Procedures

Print the public keys: rerun `bootstrap/secure-enclave-keys.sh`, or
`cat ~/.ssh/id_ecdsa_sk_rk_git.pub ~/.ssh/id_ecdsa_sk_rk_hosts.pub`.

Rename the Mac or retitle an entry: nothing on the Mac changes. GitHub cannot
edit a key's title, so delete the entry in
[GitHub's SSH key settings](https://github.com/settings/keys) and add the same
public key again under the new title. Edit the comment on each `authorized_keys`
line.

Replace a key, where `<label>` is `git` or `hosts`:

```sh
sc_auth list-ctk-identities
sc_auth delete-ctk-identity -h <hash of the <label> identity>
rm ~/.ssh/id_ecdsa_sk_rk_<label> ~/.ssh/id_ecdsa_sk_rk_<label>.pub
bootstrap/secure-enclave-keys.sh
```

For `git`, add the new key's two entries and delete the old key's
`Authentication Key` entry in
[GitHub's SSH key settings](https://github.com/settings/keys). Keep the old
key's `Signing Key` entry until every commit it signed is pushed, or for good:
GitHub checks a commit's signature when it is pushed, so deleting the entry
first leaves those commits `Unverified`, and the deleted key can sign nothing
new. For `hosts`, replace the old key's line in each `authorized_keys`.

Retire a key: delete the identity and the handle files as above. For `git`,
delete the `Authentication Key` entry, keeping or deleting the `Signing Key`
entry as above; for `hosts`, delete its `authorized_keys` lines.

Restore: a Mac restored from a backup, or migrated from another, can have a
handle or identity that names a key its Secure Enclave does not hold, and SSH
and signing with that key fail. So can an export that fails with the screen
unlocked. Replace the key.

Another Secure Enclave identity: the script refuses when the Mac has one, such
as a smart-card identity, one another tool created, or the `git-personal`
identity an earlier version of this setup created. List them with
`sc_auth list-ctk-identities`, and delete one only after confirming what it
belongs to; a Mac that must keep another identity cannot use this setup.

A lost Mac: delete its `Authentication Key` entry in
[GitHub's SSH key settings](https://github.com/settings/keys) from any browser,
and its `Signing Key` entry too unless commits it signed are still to be pushed
from another machine. Delete the `authorized_keys` lines whose comment names it.

### Existing Macs

A Mac whose `git` key came from an earlier version of the script reruns
`bootstrap/secure-enclave-keys.sh`, on macOS 27 or later, to get its `hosts`
key, and adds that key to the machines it logs in to before relying on them. Its
`git` handle stays valid. Until the `hosts` handle exists, SSH to hosts other
than GitHub fails; GitHub and `switch-home` are unaffected.

Earlier versions installed the `git` key's handle as
`~/.ssh/git_secure_enclave`. `switch-home` moves it and its `.pub` to
`~/.ssh/id_ecdsa_sk_rk_git`, the conventional `id_ecdsa_sk_rk_<label>` name, and
repoints each jj workspace's signing config to match; the key itself, and its
entries on GitHub, stay the same. A Mac that reruns the script before switching
gets a fresh export under the new name instead, and the old file is left unused;
delete it. To activate a Home Manager generation from before this rename, first
move the handle back with
`mv ~/.ssh/id_ecdsa_sk_rk_git ~/.ssh/git_secure_enclave` and
`mv ~/.ssh/id_ecdsa_sk_rk_git.pub ~/.ssh/git_secure_enclave.pub`; otherwise that
generation's git, jj, and SSH configs name a missing file. After activating it,
run `jjx ensure` in each jj workspace: the switch repointed each workspace's
`signing.key` at `~/.ssh/id_ecdsa_sk_rk_git`, and `jjx ensure` rewrites it from
git's current `user.signingKey`, without which signing on push fails.

SSH to other hosts used to go through the 1Password agent, from a dedicated
vault per Mac selected by `~/.config/1Password/ssh/agent.toml`. Once the `hosts`
key logs in everywhere it is needed, turn off the 1Password SSH agent, archive
the Mac's vault, delete `agent.toml`, and remove the old 1Password keys from
each machine's `authorized_keys`; the `switch-home` that moves SSH to the
`hosts` key removes `~/.1password/agent.sock` itself. The 1Password app and CLI
stay for passwords.

A Mac that used 1Password for GitHub runs the script and adds the `git` key's
two entries before the `switch-home` that moves GitHub to the key, because
afterwards GitHub SSH and signing use only the key. Until the `git` handle
exists, `switch-home` refuses before changing anything and says to run the
script, so every Home Manager switch on that Mac waits for it. The script runs
in any state, because it skips the jj snapshot that the `nix` wrapper takes.

The switch repoints each jj workspace's repository config from the old signing
selector to the handle. Activating a configuration from before this change
afterwards leaves those workspaces unable to sign until `jjx ensure` runs in
each; meanwhile, `NIX_SKIP_JJ_SNAPSHOT=1` lets Nix commands run without the jj
snapshot.

The 1Password GitHub keys stay registered on GitHub, and the
`~/.ssh/github_personal_authentication.pub` and
`~/.ssh/github_personal_signing.pub` selector files stay on disk, unused, until
the user deletes them.

## Verify

```sh
ssh -G github.com
ssh -G <other host>
ssh -T git@github.com
git ls-remote git@github.com:jkearse3/dotfiles-private >/dev/null
```

The effective GitHub configuration must use `git`, `identityagent none`,
`securitykeyprovider /usr/lib/ssh-keychain.dylib`, `IdentitiesOnly yes`, and
`~/.ssh/id_ecdsa_sk_rk_git` as its only `identityfile`; `ssh -G` for any other
host must show the same settings with `~/.ssh/id_ecdsa_sk_rk_hosts` as its only
`identityfile`. GitHub's successful `ssh -T` greeting still exits with status 1
because it provides no shell. In a terminal, each connection prints
`Confirm user presence for key ECDSA-SK SHA256:…`; the key does not wait for a
touch, and ssh prints the notice for every key of its kind.

On a machine whose `authorized_keys` lists this Mac's `hosts` key,
`ssh -v <host> true 2>&1 | grep -E 'Offering|Server accepts'` names that key's
fingerprint, also with 1Password quit, and a Rex `ssh://` connection to it logs
in the same way, since Rex runs the system `ssh` with this configuration.

Create a disposable Git commit and confirm its raw object contains an SSH
signature made with no approval prompt. Jujutsu should sign own-authored commits
as it writes them, so a push leaves their commit IDs and committer timestamps
unchanged, and sign any own-authored mutable commit that is still unsigned
before push. The user selects a disposable remote, pushes the test commit, and
confirms GitHub displays `Verified`.

Jujutsu signs every commit it writes, including working-copy snapshots, with the
Secure Enclave key, so no unanswered prompt stops it. Tooling that runs `jj` in
the background, such as a prompt or editor integration, must still pass
`--ignore-working-copy` so it never snapshots and never signs. The `nix` wrapper
snapshots before every Nix command run inside a jj repository, including the
ones direnv's `use flake` runs; `NIX_SKIP_JJ_SNAPSHOT=1` skips the snapshot (see
[Working-Copy Snapshots](architecture.md#working-copy-snapshots)).

## Remote Use

Remote work runs on the machine itself, in Rex and herdr sessions reached from
another computer or a phone over SSH through the machine's own Tailscale, at
`ssh://<user>@<host>.<tailnet>.ts.net` for Rex. Remote Login must be on, and
each connecting device's public key goes into `~/.ssh/authorized_keys` by hand,
because this configuration does not manage that file. The Rex iOS app makes its
key under Settings → Remote Hosts → SSH Key. Rex's own Tailscale pairing is not
used: the Mac app pairs only through a separate Rex device on the tailnet, and
cannot keep its server listening on the machine's own tailnet address across
restarts. Commands in those panes use the machine's own keys, so no agent is
forwarded. Fetch, push, commit signing, the snapshot before each Nix command,
and SSH onward to other hosts use the Secure Enclave keys and need no approval,
so they work from a pane opened remotely. The keys keep working across reboots
once the user has logged in at the Mac.

`sudo` asks for the password in the terminal (see
[Installation](installation.md#activate-nix-darwin)), so `switch-system` can be
answered from a remote pane.

When GitHub cannot be reached, a switch can read `dotfiles-private` from the
`~/dotfiles-private` checkout instead of fetching it over SSH. The checkout must
be current, and Nix does not see files created since the last `jj` command.

```sh
DOTFILES_PRIVATE_LOCAL=1 nix run .#switch-system
```

The machine must also stay awake and reachable: Rex and herdr cannot reach a
sleeping machine's sessions. This configuration does not manage that.

## Additional GitHub Accounts

This setup supports one GitHub account per Mac. GitHub attaches a key to one
account only, so another account would need its own key, a distinct SSH host
alias, URL routing for that account's repositories, and the corresponding VCS
identity scope, which this configuration does not provide. Author identities
that map to the existing GitHub account share the existing key.

## Recovery

If activation fails, restore `~/.ssh/config.before-home-manager`. If a machine
is lost, delete its `git` key's entries in
[GitHub's SSH key settings](https://github.com/settings/keys) from any browser,
and the `authorized_keys` lines whose comment names it, as
[Procedures](#procedures) describes.
