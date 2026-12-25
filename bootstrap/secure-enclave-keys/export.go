package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// provider is the library through which OpenSSH reaches the Secure Enclave.
const provider = "/usr/lib/ssh-keychain.dylib"

// unnamedExport is the file `ssh-keygen -K` saves the only key it sees to before
// macOS 27. Later releases add _<label>.
const unnamedExport = "id_ecdsa_sk_rk"

// exportAndInstall exports the handle of every key and installs those of the stale
// ones, and returns their public keys by label.
//
// It installs nothing unless the export of every stale key exists and is that key's.
func (m mac) exportAndInstall(ctx context.Context, stale []enclaveKey, version macosVersion) (map[string]string, error) {
	work, err := os.MkdirTemp(m.tempRoot, "secure-enclave-keys.*")
	if err != nil {
		return nil, temporaryDirectoryError(err)
	}
	defer func() { _ = os.RemoveAll(work) }()

	exportDir := filepath.Join(work, "export")
	askpass := filepath.Join(work, "askpass")
	err = os.Mkdir(exportDir, 0o700)
	if err == nil {
		err = os.WriteFile(askpass, []byte("#!/bin/sh\necho\n"), 0o700)
	}
	if err != nil {
		return nil, temporaryDirectoryError(err)
	}

	exportErr := m.exportHandles(ctx, exportDir, askpass)

	exported := func(k enclaveKey) string {
		if version.exposesEveryKey() {
			return filepath.Join(exportDir, unnamedExport+"_"+k.label)
		}

		return filepath.Join(exportDir, unnamedExport)
	}

	publicKeys := map[string]string{}
	for _, k := range stale {
		public, err := readPublicKey(publicKeyFile(exported(k)))
		switch {
		case exportErr == nil && err == nil && isFile(exported(k)):
		case version.exposesEveryKey() && isFile(filepath.Join(exportDir, unnamedExport)):
			return nil, errors.New("ssh-keygen -K exported only one Secure Enclave key, unnamed, as releases before " +
				"macOS 27 do, though sw_vers reports a later one; make sure /usr/bin/ssh-keygen is macOS's own, then rerun")
		default:
			return nil, fmt.Errorf("cannot export the %s key's handle; unlock the screen and rerun. If it fails with the "+
				"screen unlocked, delete the identity (%s) and rerun", k.label, k.deletion())
		}

		if public.fingerprint != k.fingerprint {
			return nil, fmt.Errorf("the exported key does not match the %s identity (%s); left %s unchanged. "+
				"Delete the identity (%s) and rerun", k.label, k.fingerprint, k.handle, k.deletion())
		}

		publicKeys[k.label] = public.text
	}

	for _, k := range stale {
		if err := install(exported(k), k.handle); err != nil {
			return nil, err
		}
	}

	return publicKeys, nil
}

func temporaryDirectoryError(err error) error {
	return fmt.Errorf("cannot create a temporary directory (%w); set TMPDIR to a writable directory, then rerun", err)
}

// exportHandles saves the handle and public key of every Secure Enclave key in dir.
//
// ssh-keygen first asks for a PIN, which there is none of. It asks askpass, a program
// that answers with an empty line, because it would read the terminal otherwise.
func (m mac) exportHandles(ctx context.Context, dir, askpass string) error {
	ctx, cancel := context.WithTimeout(ctx, m.exportLimit)
	defer cancel()

	cmd := exec.CommandContext(ctx, m.sshKeygen, "-w", provider, "-K", "-N", "")
	cmd.Dir = dir
	cmd.Env = slices.DeleteFunc(slices.Clone(m.environ), func(variable string) bool {
		return strings.HasPrefix(variable, "SSH_AUTH_SOCK=")
	})
	cmd.Env = append(cmd.Env, "SSH_ASKPASS="+askpass, "SSH_ASKPASS_REQUIRE=force")

	return cmd.Run()
}

// install installs an exported handle and its public key at handle. It creates
// ~/.ssh when missing.
//
// Each file is written beside its destination and renamed over it, so neither is ever
// half written. The public key comes last: a run takes a handle for current by the
// public key beside it, so one that stopped in between is repaired by the next.
func install(exported, handle string) error {
	dir := filepath.Dir(handle)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return fmt.Errorf("cannot create %s (%w); make %s a directory you can write to, then rerun", dir, err, dir)
		}
	}

	err := stage(publicKeyFile(exported), publicKeyFile(handle), 0o644)
	if err == nil {
		err = stage(exported, handle, 0o600)
	}
	if err == nil {
		err = os.Rename(staged(handle), handle)
	}
	if err == nil {
		err = os.Rename(staged(publicKeyFile(handle)), publicKeyFile(handle))
	}
	if err != nil {
		return fmt.Errorf("cannot install the handle at %s (%w); make %s writable, then rerun", handle, err, dir)
	}

	return nil
}

// staged returns the file that destination is written to before it is replaced.
func staged(destination string) string {
	return destination + ".new"
}

// stage copies source to the staged file of destination, with mode.
func stage(source, destination string, mode os.FileMode) error {
	content, err := os.ReadFile(source)
	if err != nil {
		return err
	}

	file, err := os.OpenFile(staged(destination), os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, mode)
	if err != nil {
		return err
	}

	// The mode of a file left by an earlier run is not mode yet.
	err = file.Chmod(mode)
	if err == nil {
		_, err = file.Write(content)
	}

	return errors.Join(err, file.Close())
}
