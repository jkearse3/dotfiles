package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The labels of the identities the program creates.
const (
	gitLabel   = "git"
	hostsLabel = "hosts"
)

// key is a Secure Enclave key: the label of its identity, and the file its handle is
// installed at, with the public key beside it.
type key struct {
	label  string
	handle string
}

// publicKeyFile returns the file that holds the public key of a handle.
func publicKeyFile(handle string) string {
	return handle + ".pub"
}

// keyFor returns the key labeled label.
func (m mac) keyFor(label string) key {
	return key{label, filepath.Join(m.home, ".ssh", "id_ecdsa_sk_rk_"+label)}
}

// enclaveKey is a key whose identity exists.
type enclaveKey struct {
	key
	hash        string // The hash sc_auth deletes the identity by.
	fingerprint string // The SSH fingerprint, such as SHA256:YWzU….
}

// deletion is the command that deletes k's identity.
func (k enclaveKey) deletion() string {
	return "sc_auth delete-ctk-identity -h " + k.hash
}

// giveKeys creates or reuses the identity of each key, installs the handles that are
// missing or stale, and returns what to tell the user.
//
// Before macOS 27 it gives only the git key, and refuses a Mac with a hosts identity.
func giveKeys(ctx context.Context, m mac) (string, error) {
	version, err := m.version(ctx)
	if err != nil {
		return "", err
	}

	identities, err := m.identities(ctx)
	if err != nil {
		return "", err
	}

	labels, err := labelsToGive(identities, version)
	if err != nil {
		return "", err
	}

	identities, err = m.createMissing(ctx, labels, identities, version)
	if err != nil {
		return "", err
	}

	keys, err := m.enclaveKeys(ctx, labels, identities)
	if err != nil {
		return "", err
	}

	publicKeys := map[string]string{}
	var stale []enclaveKey
	for _, k := range keys {
		if public, ok := installedPublicKey(k); ok {
			publicKeys[k.label] = public
		} else {
			stale = append(stale, k)
		}
	}

	if len(stale) > 0 {
		exported, err := m.exportAndInstall(ctx, stale, version)
		if err != nil {
			return "", err
		}

		maps.Copy(publicKeys, exported)
	}

	return instructions(m.keyFor(gitLabel).handle, publicKeys[gitLabel], publicKeys[hostsLabel], version), nil
}

// labelsToGive returns the labels of the keys a Mac with identities can have. It
// refuses identities the program does not handle.
func labelsToGive(identities []identity, version macosVersion) ([]string, error) {
	labels := []string{gitLabel, hostsLabel}
	found := map[string]identity{}
	for _, id := range identities {
		if _, isRepeated := found[id.label]; isRepeated || !slices.Contains(labels, id.label) {
			return nil, fmt.Errorf(
				"this Mac has Secure Enclave identities other than one each labeled %s, and this script handles only "+
					`those; list them with sc_auth list-ctk-identities and see docs/ssh.md, "Procedures"`,
				strings.Join(labels, " and "))
		}

		found[id.label] = id
	}

	if version.exposesEveryKey() {
		return labels, nil
	}

	if hosts, ok := found[hostsLabel]; ok {
		return nil, fmt.Errorf(
			"this Mac has a Secure Enclave hosts identity, but macOS %s exposes only one Secure Enclave key to SSH, so "+
				"the git key cannot work beside it; delete it (sc_auth delete-ctk-identity -h %s) or update to macOS 27 "+
				"or later, then rerun", version.text, hosts.hash)
	}

	return []string{gitLabel}, nil
}

// createMissing creates an identity for each of labels that identities lacks, once
// preflight passes, and returns the identities the Mac then has.
func (m mac) createMissing(
	ctx context.Context, labels []string, identities []identity, version macosVersion,
) ([]identity, error) {
	found := identityLabels(identities)
	missing := slices.DeleteFunc(slices.Clone(labels), func(label string) bool { return slices.Contains(found, label) })
	if len(missing) == 0 {
		return identities, nil
	}

	if err := m.preflight(ctx, missing, identities, version); err != nil {
		return nil, err
	}

	for _, label := range missing {
		if err := m.createIdentity(ctx, label); err != nil {
			return nil, err
		}
	}

	identities, err := m.identities(ctx)
	if err != nil {
		return nil, err
	}

	if !slices.Equal(identityLabels(identities), labels) {
		return nil, fmt.Errorf(
			"created the Secure Enclave identities, but sc_auth does not list exactly %s; "+
				"see what sc_auth list-ctk-identities lists, then rerun", strings.Join(labels, " and "))
	}

	return identities, nil
}

// identityLabels returns the sorted labels of identities.
func identityLabels(identities []identity) []string {
	var labels []string
	for _, id := range identities {
		labels = append(labels, id.label)
	}
	slices.Sort(labels)

	return labels
}

// enclaveKeys returns the key of each of labels, all of which identities has.
func (m mac) enclaveKeys(ctx context.Context, labels []string, identities []identity) ([]enclaveKey, error) {
	hashes := map[string]string{}
	for _, id := range identities {
		hashes[id.label] = id.hash
	}

	fingerprints, err := m.fingerprints(ctx)
	if err != nil {
		return nil, err
	}

	var keys []enclaveKey
	for _, label := range labels {
		k := enclaveKey{m.keyFor(label), hashes[label], fingerprints[label]}
		if !strings.HasPrefix(k.fingerprint, "SHA256:") {
			return nil, fmt.Errorf(
				"cannot read the SSH fingerprint of the %s identity from sc_auth list-ctk-identities -t ssh; "+
					"delete the identity (%s), %s, and %s, then rerun and add the new key where the old one was",
				label, k.deletion(), k.handle, publicKeyFile(k.handle))
		}

		keys = append(keys, k)
	}

	return keys, nil
}

// installedPublicKey returns the public key installed for k. It is not ok when k's
// handle is missing or the public key beside it is not k's.
func installedPublicKey(k enclaveKey) (public string, ok bool) {
	if !isFile(k.handle) {
		return "", false
	}

	installed, err := readPublicKey(publicKeyFile(k.handle))

	return installed.text, err == nil && installed.fingerprint == k.fingerprint
}

// isFile reports whether path is a file, which is false when it cannot be looked up,
// such as in a ~/.ssh this user cannot search. The step that next touches path then
// reports the error.
func isFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.Mode().IsRegular()
}

// publicKey is an OpenSSH public key.
type publicKey struct {
	text        string // The type and key, without a comment.
	fingerprint string
}

// readPublicKey reads the first line of an OpenSSH public key file.
func readPublicKey(path string) (publicKey, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return publicKey{}, err
	}

	line, _, _ := strings.Cut(string(content), "\n")
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return publicKey{}, fmt.Errorf("%s holds no public key", path)
	}

	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		return publicKey{}, fmt.Errorf("%s holds no public key: %w", path, err)
	}

	// A key starts with its type, after the type's length.
	keyType := binary.BigEndian.AppendUint32(nil, uint32(len(fields[0])))
	if !bytes.HasPrefix(blob, append(keyType, fields[0]...)) {
		return publicKey{}, fmt.Errorf("%s holds no public key: it is not of type %s", path, fields[0])
	}

	digest := sha256.Sum256(blob)

	return publicKey{
		text:        fields[0] + " " + fields[1],
		fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(digest[:]),
	}, nil
}
