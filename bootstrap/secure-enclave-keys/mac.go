package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// mac is the Mac to give keys to: where its files go, and macOS's own tools.
type mac struct {
	home     string // The directory that holds .ssh.
	tempRoot string // The directory for temporary files.

	scAuth, sshKeygen, swVers string   // The tools' paths.
	provider                  string   // The library ssh-keygen reaches the Secure Enclave through.
	environ                   []string // The environment the tools run in.

	exportLimit time.Duration // How long an export of the handles may take.
}

// thisMac returns the Mac the program runs on. Its tools are macOS's own, and so are
// the programs they run in turn, whatever the user's PATH holds.
func thisMac() mac {
	return mac{
		home:        os.Getenv("HOME"),
		tempRoot:    os.TempDir(),
		scAuth:      "/usr/sbin/sc_auth",
		sshKeygen:   "/usr/bin/ssh-keygen",
		swVers:      "/usr/bin/sw_vers",
		provider:    provider,
		environ:     append(os.Environ(), "PATH=/usr/bin:/bin:/usr/sbin:/sbin"),
		exportLimit: 30 * time.Second,
	}
}

// toolOutput runs tool with args and returns its standard output.
//
// The error of a failed run is cause, then the tool's standard error folded into one
// line, then nextStep, so the tool's own reason, such as an OSStatus, is kept.
func (m mac) toolOutput(ctx context.Context, cause, nextStep, tool string, args ...string) (string, error) {
	var stdout, stderr strings.Builder
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Env = m.environ
	cmd.Stdin = os.Stdin
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	// sc_auth is a script, and the program it runs can outlive it when canceled.
	cmd.WaitDelay = time.Second

	err := cmd.Run()
	if err == nil {
		return stdout.String(), nil
	}

	prefix := filepath.Base(tool) + ": "
	reason := strings.Join(strings.Fields(stderr.String()), " ")
	if reason == "" {
		reason = err.Error()
	}

	return "", fmt.Errorf("%s (%s%s); %s", cause, prefix, strings.TrimPrefix(reason, prefix), nextStep)
}

// macosVersion is a macOS version, such as 27.2.1.
type macosVersion struct {
	text  string
	major uint64
}

// exposesEveryKey reports whether OpenSSH sees every Secure Enclave key, and saves
// each under its label, rather than only one, unnamed.
func (v macosVersion) exposesEveryKey() bool {
	return v.major >= 27
}

func (m mac) version(ctx context.Context) (macosVersion, error) {
	text, err := m.toolOutput(ctx,
		"cannot read the macOS version",
		"make sw_vers -productVersion work in this terminal, then rerun",
		m.swVers, "-productVersion")
	if err != nil {
		return macosVersion{}, err
	}

	return parseVersion(strings.TrimSpace(text))
}

func parseVersion(text string) (macosVersion, error) {
	major, _, _ := strings.Cut(text, ".")
	number, err := strconv.ParseUint(major, 10, 64)
	if err != nil {
		return macosVersion{}, fmt.Errorf(
			"cannot read the macOS version from sw_vers -productVersion, which printed %s; "+
				"make it print a version such as 27.2.1, then rerun", shellQuote(text))
	}

	return macosVersion{text, number}, nil
}

// identity is a Secure Enclave identity as sc_auth lists it.
type identity struct {
	label string
	hash  string // The Public Key Hash column.
}

// identities lists the Mac's Secure Enclave identities, with the hash that options
// select.
func (m mac) identities(ctx context.Context, options ...string) ([]identity, error) {
	table, err := m.toolOutput(ctx,
		"cannot list Secure Enclave identities",
		"make sc_auth list-ctk-identities work in this terminal, then rerun",
		m.scAuth, append([]string{"list-ctk-identities"}, options...)...)
	if err != nil {
		return nil, err
	}

	return parseIdentities(table)
}

// fingerprints returns the SSH fingerprint of each identity by its label.
func (m mac) fingerprints(ctx context.Context) (map[string]string, error) {
	rows, err := m.identities(ctx, "-t", "ssh")
	if err != nil {
		return nil, err
	}

	fingerprints := map[string]string{}
	for _, row := range rows {
		fingerprints[row.label] = row.hash
	}

	return fingerprints, nil
}

// parseIdentities reads the rows of `sc_auth list-ctk-identities`.
//
// sc_auth pads each column with spaces to its widest value, counted in characters,
// and labels may contain spaces, so a column is cut where its title starts. The
// label ends where the Common Name column starts.
func parseIdentities(table string) ([]identity, error) {
	lines := strings.Split(table, "\n")
	for len(lines) > 0 && !strings.HasPrefix(lines[0], "Key Type") {
		lines = lines[1:]
	}

	var starts []int
	end := 0
	for _, title := range []string{"Public Key Hash", "Prot", "Label", "Common Name"} {
		if len(lines) == 0 || !strings.Contains(lines[0][end:], title) {
			return nil, errors.New("cannot read sc_auth's identity list, which lacks its column headers; compare what " +
				"sc_auth list-ctk-identities prints with what parseIdentities in bootstrap/secure-enclave-keys/mac.go reads")
		}

		start := end + strings.Index(lines[0][end:], title)
		starts = append(starts, start)
		end = start + len(title)
	}
	hashAt, protectionAt, labelAt, commonNameAt := starts[0], starts[1], starts[2], starts[3]

	var identities []identity
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}

		row := []rune(line)
		identities = append(identities, identity{
			label: column(row, labelAt, commonNameAt),
			hash:  column(row, hashAt, protectionAt),
		})
	}

	return identities, nil
}

// column returns the value of row between two offsets, which a short row may not
// reach.
func column(row []rune, start, end int) string {
	start, end = min(start, len(row)), min(end, len(row))

	return strings.Trim(string(row[start:end]), " ")
}

// createIdentity creates a Secure Enclave identity that signs without Touch ID.
func (m mac) createIdentity(ctx context.Context, label string) error {
	// Without -N, sc_auth uses the label as the Common Name.
	_, err := m.toolOutput(ctx,
		"cannot create the Secure Enclave "+label+" identity",
		"fix what sc_auth reports, then rerun",
		m.scAuth, "create-ctk-identity", "-l", label, "-k", "p-256-ne", "-t", "none")

	return err
}
