package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestMain lets the test binary stand in for each program that the program and its
// wrapper run, so no test reaches the Secure Enclave or the user's ~/.ssh. Started
// through a link of one of these names, the test binary is that program.
func TestMain(m *testing.M) {
	standIns := map[string]func(args []string) error{
		"nix":                 standInNix,
		"sc_auth":             standInSCAuth,
		"secure-enclave-keys": runOnFakeMac,
		"ssh-keygen":          standInSSHKeygen,
		"sw_vers":             standInSWVers,
	}
	standIn, ok := standIns[filepath.Base(os.Args[0])]
	if !ok {
		os.Exit(m.Run())
	}

	if err := standIn(os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// runOnFakeMac is the program itself, on the fake Mac and with the tools beside it.
func runOnFakeMac([]string) error {
	os.Exit(runProcess(macOf(os.Getenv(fakeMacVariable), filepath.Dir(os.Args[0]))))

	return nil
}

// installStandIns returns a new directory that holds a link for each of names.
func installStandIns(t *testing.T, names ...string) string {
	t.Helper()

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	for _, name := range names {
		if err := os.Symlink(binary, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}

// fakeMac is what the stand-ins for macOS's tools act on. They find it, as JSON, in
// the directory that fakeMacVariable names.
type fakeMac struct {
	Version    string // Empty means 27.2.1.
	Identities []fakeIdentity

	ListFails, CreateFails bool
	CreateIsLost           bool // Creating an identity succeeds without one.
	HasNoFingerprints      bool // sc_auth lists other hashes with -t ssh.
	HasNoFingerprintsYet   bool // sc_auth fails with -t ssh when there is no identity.

	ExportIsLocked  bool // Exporting fails, as with a locked screen.
	ExportHangs     bool // Exporting takes a minute more once it saved the files.
	ExportsNoHandle bool // Only public keys are exported.
	ExportsOtherKey bool
	ExportsOnlyOne  bool // Only the first key is exported, unnamed, as before macOS 27.
}

type fakeIdentity struct {
	Label, Hash, CommonName string
	Key                     fakeKey
}

// fakeKey is a public key, with the fingerprint that macOS's own ssh-keygen printed
// for it.
type fakeKey struct{ Text, Fingerprint string }

var (
	gitKey = fakeKey{
		"sk-ecdsa-sha2-nistp256@openssh.com AAAAInNrLWVjZHNhLXNoYTItbmlzdHAyNTZAb3BlbnNzaC5jb20AAAAIbmlzdHAyNTYAAABBBL/n22YrprdERNF+WwtZxZJnpmdj8WIwmhS59kgdQRiPOAZuqnVNkklt29Ri149P9zHMm35K1pn6HTzaTJnMIpkAAAAEc3NoOg==",
		"SHA256:YWzUCewiX7uCUIosWGOD3VB1PBr8QQd8/vtAgDkJ4a0",
	}
	hostsKey = fakeKey{
		"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBB9Sb1laGJ/NggFhP9EJjrnvpuyqndIbuGvbV7ir6yTC3WQ/zEVQhTl4AoaVt/E8euSTdYIDJNfzT4KsnzsCx8M=",
		"SHA256:XLKijCGk2lU/mN0WQ9byjH9gV0tCkuA7JzdRPanfbKc",
	}
	otherKey = fakeKey{
		"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBDKLH8ALOVLmZBEbSMLZn5Kz4fF2AAgNlYgIoCEED0Kb3YFSrYNwHVjxEVfB5Au8x5W9vvrutc5fDcYhbAtUpio=",
		"SHA256:Bg3Cc2u1n2kJyPiyTyck876w2TQnqbIGTcsLJlRW7EI",
	}
)

// The identities the program creates, as the stand-in sc_auth creates them.
var (
	gitIdentity   = fakeIdentity{"git", "F7D94CA2A0F18E471C38856CD5BAF175A5EBAB96", "git", gitKey}
	hostsIdentity = fakeIdentity{"hosts", "0000000000000000000000000000000000000002", "hosts", hostsKey}
)

const fakeMacVariable = "FAKE_MAC"

// loadFakeMac returns the fake Mac in dir.
func loadFakeMac(dir string) (fake fakeMac, err error) {
	content, err := os.ReadFile(filepath.Join(dir, "mac.json"))
	if err != nil {
		return fakeMac{}, err
	}

	return fake, json.Unmarshal(content, &fake)
}

func (fake fakeMac) save(dir string) error {
	content, err := json.Marshal(fake)
	if err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, "mac.json"), content, 0o600)
}

// startStandIn records that a stand-in for tool runs with args and returns the
// directory of its fake Mac.
func startStandIn(tool string, args []string) (dir string, fake fakeMac, err error) {
	dir = os.Getenv(fakeMacVariable)
	log, err := os.OpenFile(filepath.Join(dir, "log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return "", fakeMac{}, err
	}

	_, err = fmt.Fprintln(log, tool, strings.Join(args, " "))
	if err := errors.Join(err, log.Close()); err != nil {
		return "", fakeMac{}, err
	}

	fake, err = loadFakeMac(dir)

	return dir, fake, err
}

func standInSWVers(args []string) error {
	_, fake, err := startStandIn("sw_vers", args)
	if err != nil {
		return err
	}

	if !slices.Equal(args, []string{"-productVersion"}) {
		return errors.New("unsupported arguments")
	}

	version := fake.Version
	if version == "" {
		version = "27.2.1"
	}

	return printOut(version + "\n")
}

// errTool is an error as sc_auth prints one, on two lines.
var errTool = errors.New("error -25300\n  (stand-in failure)")

func standInSCAuth(args []string) error {
	dir, fake, err := startStandIn("sc_auth", args)
	if err != nil {
		return err
	}

	switch command := strings.Join(args, " "); {
	case strings.HasPrefix(command, "list-ctk-identities") && fake.ListFails:
		return errTool
	case command == "list-ctk-identities -t ssh" && fake.HasNoFingerprintsYet && len(fake.Identities) == 0:
		return errTool
	case command == "list-ctk-identities":
		return printOut(fake.table(func(id fakeIdentity) string { return id.Hash }))
	case command == "list-ctk-identities -t ssh" && !fake.HasNoFingerprints:
		return printOut(fake.table(func(id fakeIdentity) string { return id.Key.Fingerprint }))
	case command == "list-ctk-identities -t ssh":
		return printOut(fake.table(func(id fakeIdentity) string { return id.Hash }))
	case strings.HasPrefix(command, "create-ctk-identity") && fake.CreateFails:
		return errTool
	case strings.HasPrefix(command, "create-ctk-identity") && fake.CreateIsLost:
		return nil
	case command == "create-ctk-identity -l git -k p-256-ne -t none":
		fake.Identities = append(fake.Identities, gitIdentity)
	case command == "create-ctk-identity -l hosts -k p-256-ne -t none":
		fake.Identities = append(fake.Identities, hostsIdentity)
	default:
		return errors.New("unsupported arguments")
	}

	return fake.save(dir)
}

// table prints the identities as sc_auth does: each column padded with spaces to its
// widest value in characters, then one more space.
func (fake fakeMac) table(hash func(fakeIdentity) string) string {
	rows := [][]string{{
		"Key Type", "Public Key Hash", "Prot", "Label", "Common Name", "Email Address", "Valid To", "Valid",
	}}
	for _, id := range fake.Identities {
		rows = append(rows, []string{
			"p-256-ne", hash(id), "none", id.Label, id.CommonName, "", "2027-11-27, 12:42\u202fPM", "YES",
		})
	}

	widths := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, value := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(value))
		}
	}

	var table strings.Builder
	for _, row := range rows {
		for i, value := range row {
			table.WriteString(value + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(value)+1))
		}
		table.WriteString("\n")
	}

	return table.String()
}

// standInSSHKeygen exports the handles into the current directory, as `ssh-keygen -K`
// does.
func standInSSHKeygen(args []string) error {
	dir, fake, err := startStandIn("ssh-keygen", args)
	if err != nil {
		return err
	}

	if err := requireUnattended(args); err != nil {
		return err
	}

	if fake.ExportIsLocked {
		return errors.New("unable to load resident keys: invalid format")
	}

	for _, id := range fake.Identities {
		name := "id_ecdsa_sk_rk_" + id.Label
		if fake.ExportsOnlyOne {
			name = "id_ecdsa_sk_rk"
		}
		if fake.ExportsOtherKey {
			id.Key = otherKey
		}

		if err := os.WriteFile(name+".pub", []byte(id.Key.Text+" ssh:\n"), 0o644); err != nil {
			return err
		}
		if fake.ExportsNoHandle {
			continue
		}
		if err := os.WriteFile(name, []byte(handleOf(id.Key)), 0o600); err != nil {
			return err
		}

		if fake.ExportsOnlyOne {
			break
		}
	}

	if fake.ExportHangs {
		// The file appears with its content, as the test stops this once it does.
		pid := filepath.Join(dir, "pid")
		if err := errors.Join(
			os.WriteFile(pid+".new", []byte(strconv.Itoa(os.Getpid())), 0o600),
			os.Rename(pid+".new", pid),
		); err != nil {
			return err
		}

		time.Sleep(time.Minute)
	}

	return nil
}

// handleOf returns the handle the stand-in ssh-keygen exports for a key.
func handleOf(k fakeKey) string {
	return "stand-in handle of " + k.Fingerprint + "\n"
}

// requireUnattended refuses an export that would ask the user something: ssh-keygen
// asks for a PIN, and for a passphrase unless -N gives one. It also refuses one that
// would reach an SSH agent.
func requireUnattended(args []string) error {
	// The log shows the tests which provider follows -w.
	if len(args) != 5 || args[0] != "-w" || !slices.Equal(args[2:], []string{"-K", "-N", ""}) {
		return errors.New("unsupported arguments")
	}

	if _, ok := os.LookupEnv("SSH_AUTH_SOCK"); ok || os.Getenv("SSH_ASKPASS_REQUIRE") != "force" {
		return errors.New("the export would use the agent or the terminal")
	}

	pin, err := exec.Command(os.Getenv("SSH_ASKPASS"), "Enter PIN for authenticator: ").Output()
	if err != nil || string(pin) != "\n" {
		return fmt.Errorf("the PIN is %q, not empty: %w", pin, err)
	}

	return nil
}

// printOut prints text as a stand-in's output.
func printOut(text string) error {
	_, err := os.Stdout.WriteString(text)

	return err
}

func TestStandInListsIdentitiesLikeSCAuth(t *testing.T) {
	t.Parallel()

	// The real sc_auth printed these files for one identity, and for none.
	captured := fakeMac{Identities: []fakeIdentity{
		{"git-personal", gitIdentity.Hash, "Git - Fixture Mac - Secure Enclave", gitKey},
	}}
	for file, table := range map[string]string{
		"sc_auth-list.txt":       captured.table(func(id fakeIdentity) string { return id.Hash }),
		"sc_auth-list-ssh.txt":   captured.table(func(id fakeIdentity) string { return id.Key.Fingerprint }),
		"sc_auth-list-empty.txt": fakeMac{}.table(nil),
	} {
		want, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}

		if table != string(want) {
			t.Errorf("%s: got\n%s\nwant\n%s", file, table, want)
		}
	}
}
