// Command secure-enclave-keys gives this Mac its Secure Enclave SSH keys: git for
// GitHub, and hosts for logins to every other host. See docs/ssh.md, "Secure
// Enclave Keys".
//
// It creates whichever of the Secure Enclave identities labeled git and hosts the
// Mac lacks, exports their handles to ~/.ssh/id_ecdsa_sk_rk_git and
// ~/.ssh/id_ecdsa_sk_rk_hosts, and prints each public key with where to add it, and
// the GIT_SSH_COMMAND line that lets Nix fetch dotfiles-private before Home Manager
// configures SSH. Nothing per-Mac is stored: each identity's Common Name is its
// label, and the user names the Mac where each key is added. A rerun reuses the
// identities and, when the handles already match them, only prints. It never
// contacts GitHub or any host.
//
// Creating an identity is its first change, so it first checks what it can of the
// steps that follow. An export can still fail then, such as with the screen locked, and
// a rerun continues from there.
//
// The hosts key needs macOS 27 or later, whose `ssh-keygen -K` saves each key to
// id_ecdsa_sk_rk_<label>. Earlier releases expose only one Secure Enclave key to
// OpenSSH, saved unnamed as id_ecdsa_sk_rk, so there the program gives the Mac only
// its git key, says that the hosts key needs macOS 27, and refuses a Mac that
// already has a hosts identity.
//
// bootstrap/secure-enclave-keys.sh builds and runs it on a Mac that has only Nix, so
// it imports nothing but the standard library: any other module would have to be
// downloaded first. Every refusal or failure exits 1 with one secure-enclave-keys:
// line on standard error, naming the cause and the next step.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
)

const usage = `Usage: bootstrap/secure-enclave-keys.sh

Gives this Mac its Secure Enclave git key, and on macOS 27 or later its hosts
key, and prints where to add each.
`

func main() {
	os.Exit(runProcess(thisMac()))
}

// runProcess runs the program on m with the arguments and output of this process,
// until Ctrl-C, and returns its exit status.
func runProcess(m mac) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	return run(ctx, m, os.Args[1:], os.Stdout, os.Stderr)
}

// run runs the program on m and returns its exit status, 130 when ctx was canceled
// by Ctrl-C.
func run(ctx context.Context, m mac, args []string, stdout, stderr io.Writer) int {
	text, err := answer(ctx, m, args)
	if ctx.Err() != nil {
		return 130
	}

	if err == nil {
		_, err = io.WriteString(stdout, text)
	}
	if err != nil {
		// Joined errors are on lines of their own.
		_, _ = fmt.Fprintln(stderr, "secure-enclave-keys:", strings.ReplaceAll(err.Error(), "\n", ", "))
		return 1
	}

	return 0
}

// answer returns what the command line args prints.
func answer(ctx context.Context, m mac, args []string) (string, error) {
	switch {
	case len(args) > 0 && (args[0] == "-h" || args[0] == "--help"):
		return usage, nil
	case len(args) > 0:
		return "", fmt.Errorf("unknown argument %s; see bootstrap/secure-enclave-keys.sh --help", shellQuote(args[0]))
	case m.home == "":
		return "", errors.New("HOME is not set; set it to your home directory, then rerun")
	default:
		return giveKeys(ctx, m)
	}
}
