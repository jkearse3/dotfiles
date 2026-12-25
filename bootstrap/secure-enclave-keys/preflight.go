package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// preflight checks that what follows the creation of the identities labeled missing
// can work, so that a Mac the program cannot finish keeps the identities it has. It
// leaves nothing behind.
//
// It passes over what it cannot be sure of, because refusing a Mac that works is worse
// than failing later: the identities are kept then, and a rerun uses them.
func (m mac) preflight(ctx context.Context, missing []string, identities []identity, version macosVersion) error {
	files := []string{m.sshKeygen}
	if version.exposesEveryKey() {
		// Earlier releases may have the library only in the system's shared cache.
		files = append(files, m.provider)
	}
	for _, file := range files {
		if _, err := os.Stat(file); err != nil {
			return fmt.Errorf("cannot export a key without %s, which is part of macOS (%w); update macOS, then rerun", file, err)
		}
	}

	// What sc_auth lists with -t ssh on a Mac without identities is not known.
	if len(identities) > 0 {
		if _, err := m.enclaveKeys(ctx, identityLabels(identities), identities); err != nil {
			return err
		}
	}

	work, err := os.MkdirTemp(m.tempRoot, "secure-enclave-keys.*")
	if err == nil {
		err = os.Remove(work)
	}
	if err != nil {
		return temporaryDirectoryError(err)
	}

	for _, label := range missing {
		if err := checkInstallable(m.keyFor(label).handle); err != nil {
			return err
		}
	}

	return nil
}

// checkInstallable fails when install could not write a handle and its public key at
// handle. It removes the staged files that an earlier run left there.
func checkInstallable(handle string) error {
	dir := filepath.Dir(handle)
	isNew, err := createDir(dir)
	if err != nil {
		return err
	}

	if isNew {
		// Nothing is in the way in a directory that this user just created.
		err = os.Remove(dir)
	} else {
		err = checkReplaceable(publicKeyFile(handle))
		if err == nil {
			err = checkReplaceable(handle)
		}
	}
	if err != nil {
		return installError(handle, err)
	}

	return nil
}

// checkReplaceable fails when destination could not be staged and replaced.
func checkReplaceable(destination string) error {
	if info, err := os.Lstat(destination); err == nil && info.IsDir() {
		return fmt.Errorf("%s is a directory", destination)
	}

	file, err := openStaged(destination, 0o600)
	if err != nil {
		return err
	}

	return errors.Join(file.Close(), os.Remove(staged(destination)))
}
