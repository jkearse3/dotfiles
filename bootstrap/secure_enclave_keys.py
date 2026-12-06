"""Give this Mac its Secure Enclave SSH keys: ``git`` for GitHub, ``hosts`` for logins.

See docs/ssh.md, "Secure Enclave Keys".

    bootstrap/secure-enclave-keys.sh

It creates whichever of the Secure Enclave identities labeled ``git`` and
``hosts`` the Mac lacks, exports their handles to ``~/.ssh/git_secure_enclave``
and ``~/.ssh/id_ecdsa_sk_rk_hosts``, and prints each public key with where to
add it, and the ``GIT_SSH_COMMAND`` line that lets Nix fetch dotfiles-private
before Home Manager configures SSH. The ``git`` key authenticates to GitHub and
signs commits; the ``hosts`` key is for logins to every other host. Nothing per-Mac
is stored: each identity's Common Name is its label, and the user names the Mac
where each key is added. A rerun reuses the identities and, when both handles
already match them, only prints. The script never contacts GitHub or any host.

The ``hosts`` key needs macOS 27 or later, whose ``ssh-keygen -K`` saves each
key to ``id_ecdsa_sk_rk_<label>``. Earlier releases expose only one Secure
Enclave key to OpenSSH, which ``ssh-keygen -K`` saves unnamed as
``id_ecdsa_sk_rk``, so there the script gives the Mac only its ``git`` key,
says that the ``hosts`` key needs macOS 27, and refuses a Mac that already has
a ``hosts`` identity.

``secure-enclave-keys.sh`` runs this file with the Python that this repository's
flake.lock pins, so a fresh Mac needs only Nix. It runs macOS's own
``sc_auth`` and ``ssh-keygen`` from a fixed ``PATH``. Every refusal or failure
exits 1 with one ``secure-enclave-keys:`` line on standard error naming the cause
and the next step. Two variables exist for its behavior test only:
SECURE_ENCLAVE_KEYS_TEST_STUBS, a directory put ahead of that ``PATH``, and
SECURE_ENCLAVE_KEYS_TEST_EXPORT_SECONDS, the export time limit.
"""

from __future__ import annotations

import os
import re
import shlex
import subprocess
import sys
import tempfile
from dataclasses import dataclass
from pathlib import Path

PROVIDER = "/usr/lib/ssh-keychain.dylib"
SYSTEM_PATH = "/usr/bin:/bin:/usr/sbin:/sbin"
DEFAULT_EXPORT_SECONDS = 30.0

USAGE = """\
Usage: bootstrap/secure-enclave-keys.sh

Gives this Mac its Secure Enclave git key, and on macOS 27 or later its hosts
key, and prints where to add each.
"""


class Failure(Exception):
    """A refusal or failure, reported as one ``secure-enclave-keys:`` line with a
    next step."""


@dataclass(frozen=True)
class Identity:
    """One row of ``sc_auth list-ctk-identities``.

    ``key_hash`` is the Public Key Hash column, which holds the identity's hash,
    or, in the ``-t ssh`` listing, its SSH fingerprint.
    """

    key_hash: str
    label: str


@dataclass(frozen=True)
class KeyFiles:
    """Where the handle and its public key are installed."""

    handle: Path

    @property
    def public_key(self) -> Path:
        """The handle's public key file, ``<handle>.pub``."""
        return self.handle.with_name(f"{self.handle.name}.pub")


@dataclass(frozen=True)
class Key:
    """One Secure Enclave key: its identity's label and its installed files."""

    label: str
    files: KeyFiles


@dataclass(frozen=True)
class Located:
    """A key whose identity exists, with that identity's hash and fingerprint."""

    key: Key
    key_hash: str
    fingerprint: str


def main(arguments: list[str]) -> int:
    """Run the script; return its exit status."""
    stubs = os.environ.get("SECURE_ENCLAVE_KEYS_TEST_STUBS", "")
    os.environ["PATH"] = SYSTEM_PATH if stubs == "" else f"{stubs}:{SYSTEM_PATH}"
    export_seconds = os.environ.get("SECURE_ENCLAVE_KEYS_TEST_EXPORT_SECONDS", "")
    ssh_directory = Path.home() / ".ssh"
    try:
        if wants_help(arguments):
            print(USAGE, end="")
            return 0
        print(
            give_keys(
                (
                    Key("git", KeyFiles(ssh_directory / "git_secure_enclave")),
                    Key("hosts", KeyFiles(ssh_directory / "id_ecdsa_sk_rk_hosts")),
                ),
                DEFAULT_EXPORT_SECONDS
                if export_seconds == ""
                else float(export_seconds),
            ),
            end="",
        )
    except Failure as failure:
        print(f"secure-enclave-keys: {failure}", file=sys.stderr)
        return 1
    except KeyboardInterrupt:
        return 130
    return 0


def wants_help(arguments: list[str]) -> bool:
    """Return whether the command line asks for help; refuse any other argument."""
    for argument in arguments:
        if argument in ("-h", "--help"):
            return True
        raise Failure(
            f"unknown argument {shlex.quote(argument)}; see bootstrap/secure-enclave-keys.sh --help"
        )
    return False


def give_keys(keys: tuple[Key, ...], export_seconds: float) -> str:
    """Create or reuse each key's identity, install its handle, and return the
    output.

    ``keys`` lists the ``git`` key first. Before macOS 27 only that key is
    given, and a Mac that already has an identity for another key is refused.
    """
    labels = [key.label for key in keys]
    described = " and ".join(labels)
    version = macos_version()
    exports_named = macos_major(version) >= 27
    identities = list_identities()
    found = [identity.label for identity in identities]
    if any(label not in labels for label in found) or len(set(found)) != len(found):
        raise Failure(
            f"this Mac has Secure Enclave identities other than one each labeled {described}, and this "
            + 'script handles only those; list them with sc_auth list-ctk-identities and see docs/ssh.md, "Procedures"'
        )

    if not exports_named:
        keys = keys[:1]
        labels = labels[:1]
        for identity in identities:
            if identity.label not in labels:
                raise Failure(
                    f"this Mac has a Secure Enclave {identity.label} identity, but macOS {version} exposes only one "
                    + f"Secure Enclave key to SSH, so the {labels[0]} key cannot work beside it; delete it "
                    + f"(sc_auth delete-ctk-identity -h {identity.key_hash}) or update to macOS 27 or later, then rerun"
                )

    missing = [key for key in keys if key.label not in found]
    for key in missing:
        # Without -N, sc_auth uses the label as the Common Name.
        _ = run_or_fail(
            f"cannot create the Secure Enclave {key.label} identity",
            "fix what sc_auth reports, then rerun",
            [
                "sc_auth",
                "create-ctk-identity",
                "-l",
                key.label,
                "-k",
                "p-256-ne",
                "-t",
                "none",
            ],
        )
    if len(missing) > 0:
        identities = list_identities()
        if sorted(identity.label for identity in identities) != sorted(labels):
            raise Failure(
                f"created the Secure Enclave identities, but sc_auth does not list exactly {' and '.join(labels)}; "
                + "see what sc_auth list-ctk-identities lists, then rerun"
            )

    hashes = {identity.label: identity.key_hash for identity in identities}
    fingerprints = {row.label: row.key_hash for row in list_identities("-t", "ssh")}
    located: list[Located] = []
    for key in keys:
        fingerprint = fingerprints.get(key.label, "")
        if not fingerprint.startswith("SHA256:"):
            raise Failure(
                f"cannot read the SSH fingerprint of the {key.label} identity from sc_auth list-ctk-identities -t ssh; "
                + f"delete the identity (sc_auth delete-ctk-identity -h {hashes[key.label]}), {key.files.handle}, and "
                + f"{key.files.public_key}, then rerun and add the new key where the old one was"
            )
        located.append(Located(key, hashes[key.label], fingerprint))

    # The os.path probes here and below answer False when they cannot look, such
    # as into a ~/.ssh this user cannot search, where Path.is_file and
    # Path.is_dir raise; the step that next touches the path then reports the
    # error in one line.
    public_keys: dict[str, str] = {}
    stale: list[Located] = []
    for entry in located:
        files = entry.key.files
        public_key = (
            read_public_key(files.public_key) if os.path.isfile(files.handle) else None
        )
        if (
            public_key is not None
            and fingerprint_of(files.public_key) == entry.fingerprint
        ):
            public_keys[entry.key.label] = public_key
        else:
            stale.append(entry)

    if len(stale) > 0:
        public_keys |= export_and_install(stale, export_seconds, exports_named)
    return output(keys, public_keys, version)


def macos_version() -> str:
    """Return the macOS version ``sw_vers -productVersion`` prints, such as
    ``27.2.1``."""
    return run_or_fail(
        "cannot read the macOS version",
        "make sw_vers -productVersion work in this terminal, then rerun",
        ["sw_vers", "-productVersion"],
    ).strip()


def macos_major(version: str) -> int:
    """Return the major release of a macOS ``version``; refuse one that has none."""
    major = version.split(".")[0]
    if not major.isdigit():
        raise Failure(
            f"cannot read the macOS version from sw_vers -productVersion, which printed {shlex.quote(version)}; "
            + "make it print a version such as 27.2.1, then rerun"
        )
    return int(major)


def export_and_install(
    stale: list[Located], export_seconds: float, exports_named: bool
) -> dict[str, str]:
    """Export every key's handle and install the stale ones; return their public
    keys by label.

    One ``ssh-keygen -K`` exports every identity in a private temporary
    directory, which is removed. ``exports_named`` says whether it saves each
    key to ``id_ecdsa_sk_rk_<label>``, as macOS 27 and later do; otherwise it
    saves the one key it exposes to ``id_ecdsa_sk_rk``. Nothing is installed
    unless every stale key's export exists and matches its identity's
    fingerprint.
    """
    temporary_next_step = "set TMPDIR to a writable directory, then rerun"
    temporary_root = os.environ.get("TMPDIR", "")
    try:
        work = tempfile.TemporaryDirectory(
            prefix="secure-enclave-keys.",
            dir="/tmp" if temporary_root == "" else temporary_root,
        )
    except OSError as error:
        raise Failure(
            f"cannot create a temporary directory ({reason(error)}); {temporary_next_step}"
        ) from None

    with work as work_name:
        export_directory = Path(work_name) / "export"
        try:
            export_directory.mkdir()
            askpass = Path(work_name) / "askpass"
            _ = askpass.write_text("#!/bin/sh\necho\n", encoding="utf-8")
            askpass.chmod(0o700)
        except OSError as error:
            raise Failure(
                f"cannot create a temporary directory ({reason(error)}); {temporary_next_step}"
            ) from None

        def exported_handle_of(entry: Located) -> Path:
            name = "id_ecdsa_sk_rk"
            return export_directory / (
                f"{name}_{entry.key.label}" if exports_named else name
            )

        exported = export_handle(export_directory, askpass, export_seconds)
        public_keys: dict[str, str] = {}
        for entry in stale:
            exported_handle = exported_handle_of(entry)
            public_key = (
                read_public_key(
                    exported_handle.with_name(f"{exported_handle.name}.pub")
                )
                if exported and os.path.isfile(exported_handle)
                else None
            )
            if (
                public_key is None
                and exports_named
                and os.path.isfile(export_directory / "id_ecdsa_sk_rk")
            ):
                # sw_vers reports macOS 27 or later, but ssh-keygen exported
                # one key, unnamed, as earlier releases do.
                raise Failure(
                    "ssh-keygen -K exported only one Secure Enclave key, unnamed, as releases before macOS 27 do, "
                    + "though sw_vers reports a later one; make sure /usr/bin/ssh-keygen is macOS's own, then rerun"
                )
            if public_key is None:
                raise Failure(
                    f"cannot export the {entry.key.label} key's handle; unlock the screen and rerun. If it fails "
                    + "with the screen unlocked, delete the identity "
                    + f"(sc_auth delete-ctk-identity -h {entry.key_hash}) and rerun"
                )
            if (
                fingerprint_of(exported_handle.with_name(f"{exported_handle.name}.pub"))
                != entry.fingerprint
            ):
                raise Failure(
                    f"the exported key does not match the {entry.key.label} identity ({entry.fingerprint}); left "
                    + f"{entry.key.files.handle} unchanged. Delete the identity "
                    + f"(sc_auth delete-ctk-identity -h {entry.key_hash}) and rerun"
                )
            public_keys[entry.key.label] = public_key

        for entry in stale:
            exported_handle = exported_handle_of(entry)
            install(
                exported_handle,
                exported_handle.with_name(f"{exported_handle.name}.pub"),
                entry.key.files,
            )
    return public_keys


def export_handle(directory: Path, askpass: Path, seconds: float) -> bool:
    """Run ``ssh-keygen -K`` in ``directory``; return whether it succeeded in time.

    The PIN prompt ``ssh-keygen -K`` asks first goes to ``askpass``, which
    answers an empty PIN, because ssh-keygen reads it from the terminal
    otherwise. An export still running after ``seconds`` is killed.
    """
    environment = {
        name: value for name, value in os.environ.items() if name != "SSH_AUTH_SOCK"
    }
    environment |= {"SSH_ASKPASS": str(askpass), "SSH_ASKPASS_REQUIRE": "force"}
    try:
        completed = subprocess.run(
            ["ssh-keygen", "-w", PROVIDER, "-K", "-N", ""],
            cwd=directory,
            env=environment,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=seconds,
            check=False,
        )
    except (OSError, subprocess.TimeoutExpired):
        return False
    return completed.returncode == 0


def install(exported_handle: Path, exported_public_key: Path, files: KeyFiles) -> None:
    """Install the exported handle (mode 0600) and public key (mode 0644).

    Each is written beside its destination as ``<name>.new`` and renamed over
    it. ``~/.ssh`` is created with mode 0700 when missing.
    """
    ssh_directory = files.handle.parent
    if not os.path.isdir(ssh_directory):
        try:
            ssh_directory.mkdir(mode=0o700)
            ssh_directory.chmod(0o700)
        except OSError as error:
            raise Failure(
                f"cannot create {ssh_directory} ({reason(error)}); make {ssh_directory} a directory you can write to, then rerun"
            ) from None
    try:
        staged = [
            (stage(exported_public_key, files.public_key, 0o644), files.public_key),
            (stage(exported_handle, files.handle, 0o600), files.handle),
        ]
        for new, destination in staged:
            os.replace(new, destination)
    except OSError as error:
        raise Failure(
            f"cannot install the handle at {files.handle} ({reason(error)}); make {ssh_directory} writable, then rerun"
        ) from None


def stage(source: Path, destination: Path, mode: int) -> Path:
    """Copy ``source`` to ``<destination>.new`` with ``mode``; return that path."""
    staged = destination.with_name(f"{destination.name}.new")
    descriptor = os.open(
        staged, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, mode
    )
    with os.fdopen(descriptor, "wb") as staged_file:
        os.fchmod(staged_file.fileno(), mode)
        _ = staged_file.write(source.read_bytes())
    return staged


def list_identities(*options: str) -> list[Identity]:
    """List the Mac's Secure Enclave identities with ``sc_auth``."""
    table = run_or_fail(
        "cannot list Secure Enclave identities",
        "make sc_auth list-ctk-identities work in this terminal, then rerun",
        ["sc_auth", "list-ctk-identities", *options],
    )
    return parse_identity_table(table)


def parse_identity_table(table: str) -> list[Identity]:
    """Read the rows of ``sc_auth list-ctk-identities [-t ssh]``.

    sc_auth pads each column to its widest value and labels may contain
    spaces, so each column is cut at the offset of its header. Only the hash
    and label are read; the label ends where the Common Name column starts.
    """
    lines = table.splitlines()
    header_index = next(
        (index for index, line in enumerate(lines) if line.startswith("Key Type")), None
    )
    titles = ("Public Key Hash", "Prot", "Label", "Common Name")
    offsets: list[int] = (
        [-1]
        if header_index is None
        else [lines[header_index].find(title) for title in titles]
    )
    if header_index is None or -1 in offsets:
        raise Failure(
            "cannot read sc_auth's identity list, which lacks its column headers; compare what "
            + "sc_auth list-ctk-identities prints with what parse_identity_table in bootstrap/secure_enclave_keys.py reads"
        )
    hash_at, protection_at, label_at, common_at = offsets

    identities: list[Identity] = []
    for row in lines[header_index + 1 :]:
        if row.strip() == "":
            continue
        identities.append(
            Identity(
                key_hash=row[hash_at:protection_at].strip(" "),
                label=row[label_at:common_at].strip(" "),
            )
        )
    return identities


def run_or_fail(cause: str, next_step: str, command: list[str]) -> str:
    """Run ``command`` and return its standard output.

    On failure, raise a Failure naming ``cause``, then the command's standard
    error folded into one line, then ``next_step``, so the tool's reason, such
    as an OSStatus, is kept without printing above that line.
    """
    tool = Path(command[0]).name
    try:
        completed = subprocess.run(
            command,
            capture_output=True,
            encoding="utf-8",
            errors="replace",
            check=False,
        )
    except OSError as error:
        raise Failure(f"{cause} ({tool}: {reason(error)}); {next_step}") from None
    if completed.returncode == 0:
        return completed.stdout

    errors = " ".join(completed.stderr.split())
    if errors == "":
        errors = f"{tool} exited {completed.returncode}"
    elif not errors.startswith(f"{tool}: "):
        errors = f"{tool}: {errors}"
    raise Failure(f"{cause} ({errors}); {next_step}")


def fingerprint_of(public_key_file: Path) -> str | None:
    """Return the SHA256 fingerprint of an OpenSSH public key file, or None."""
    try:
        completed = subprocess.run(
            ["ssh-keygen", "-l", "-f", str(public_key_file)],
            capture_output=True,
            encoding="utf-8",
            errors="replace",
            check=False,
        )
    except OSError:
        return None
    fields = completed.stdout.split()
    return fields[1] if completed.returncode == 0 and len(fields) >= 2 else None


def read_public_key(public_key_file: Path) -> str | None:
    """Return the ``<type> <key>`` fields of a public key file, or None when
    unreadable."""
    try:
        fields = public_key_file.read_text(encoding="utf-8").split("\n", 1)[0].split()
    except (OSError, UnicodeDecodeError):
        return None
    return " ".join(fields[:2]) if len(fields) >= 2 else None


def output(keys: tuple[Key, ...], public_keys: dict[str, str], version: str) -> str:
    """The success output: each key and where to add it, and GIT_SSH_COMMAND.

    Without a ``hosts`` public key, as before macOS 27, the ``hosts`` section
    says which release that key needs instead.
    """
    files = {key.label: key.files for key in keys}
    ssh_command = (
        f"ssh -i {shlex.quote(str(files['git'].handle))} -o IdentitiesOnly=yes -o IdentityAgent=none "
        + f"-o SecurityKeyProvider={PROVIDER}"
    )
    hosts_section = (
        f"""\
This Mac's Secure Enclave hosts key, for SSH logins to every other host:

  {public_keys["hosts"]}

Add it to ~/.ssh/authorized_keys on each machine this Mac should log in to,
as one line ending in a comment that names this Mac, such as
hosts@personal-laptop.
"""
        if "hosts" in public_keys
        else f"""\
This Mac runs macOS {version}, which exposes only one Secure Enclave key to
SSH. The hosts key, for SSH logins to every other host, needs macOS 27 or
later; update macOS, then rerun this script to create it.
"""
    )
    return f"""\
This Mac's Secure Enclave git key, for GitHub:

  {public_keys["git"]}

Add it on GitHub at https://github.com/settings/ssh/new twice, once as an
Authentication Key and once as a Signing Key, each with a title you choose
for this Mac.

{hosts_section}
Until Home Manager configures SSH, run this in the shell used for the install:

  export GIT_SSH_COMMAND="{double_quoted_body(ssh_command)}"
"""


def double_quoted_body(text: str) -> str:
    """Escape ``text`` for use between double quotes in a POSIX shell."""
    return re.sub(r'([\\"$`])', r"\\\1", text)


def reason(error: OSError) -> str:
    """Describe a file system error as ``<path>: <reason>``."""
    text = str(error) if error.strerror is None else error.strerror
    filename: object = error.filename
    return text if filename is None else f"{filename}: {text}"


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
