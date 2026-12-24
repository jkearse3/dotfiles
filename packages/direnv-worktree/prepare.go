package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// prepare authorizes and evaluates the .envrc of the linked worktree at the
// root worktree.
//
// A primary checkout, a repository that has not opted in, and a worktree
// without an .envrc are silently left alone. It fails when the primary
// worktree's environment is unusable, when the two .envrc files differ, and
// when the new environment fails to evaluate, which revokes its authorization.
func prepare(worktree string) error {
	isPrimary, err := git.IsPrimaryCheckout(worktree)
	if err != nil || isPrimary {
		return err
	}

	if !isEnrolled(worktree) || !isFile(envrc(worktree)) {
		return nil
	}

	primary, err := primaryCheckout(worktree)
	if err != nil {
		return err
	}

	if err := requireEvaluable(primary); err != nil {
		return err
	}

	if err := requireSameEnvrc(primary, worktree); err != nil {
		return err
	}

	return authorize(worktree)
}

// requireEvaluable fails unless the primary worktree's .envrc exists, is
// authorized, and evaluates.
func requireEvaluable(primary string) error {
	if !isFile(envrc(primary)) {
		return fmt.Errorf("primary worktree has no .envrc: %s", primary)
	}

	err := direnv("exec", primary, "true")
	if err == nil {
		err = requireNotDenied(primary)
	}
	if err != nil {
		return fmt.Errorf("primary worktree .envrc is not authorized and evaluable: %s\n%w", primary, err)
	}

	return nil
}

// requireSameEnvrc fails unless worktree's .envrc has the content of primary's.
func requireSameEnvrc(primary, worktree string) error {
	primaryContent, err := os.ReadFile(envrc(primary))
	if err != nil {
		return err
	}

	worktreeContent, err := os.ReadFile(envrc(worktree))
	if err != nil {
		return err
	}

	if !bytes.Equal(primaryContent, worktreeContent) {
		return fmt.Errorf("target .envrc differs from the authorized primary worktree: %s", worktree)
	}

	return nil
}

// authorize allows worktree's .envrc in direnv and evaluates it. When it does
// not evaluate, authorize revokes the authorization and fails.
func authorize(worktree string) error {
	if err := direnv("allow", envrc(worktree)); err != nil {
		return fmt.Errorf("could not authorize target .envrc: %s\n%w", worktree, err)
	}

	err := direnv("exec", worktree, "true")
	if err == nil {
		return nil
	}

	err = fmt.Errorf("target .envrc failed evaluation after authorization: %s\n%w", worktree, err)
	if denyErr := direnv("deny", envrc(worktree)); denyErr != nil {
		return errors.Join(err, fmt.Errorf(
			"could not revoke the failed target authorization: %s\n%w", worktree, denyErr))
	}

	return err
}

// primaryCheckout returns the primary worktree of checkout's repository. It
// fails when that worktree is gone or its path now holds another repository.
func primaryCheckout(checkout string) (string, error) {
	common, err := git.CommonDir(checkout)
	if err != nil {
		return "", err
	}

	primary, _, err := git.PrimaryWorktree(checkout)
	if err != nil {
		return "", err
	}

	primaryCommon, err := git.CommonDir(primary)
	if err != nil {
		return "", fmt.Errorf("primary Git worktree is unavailable: %s", primary)
	}

	commonInfo, err := os.Stat(common)
	if err != nil {
		return "", err
	}

	primaryInfo, err := os.Stat(primaryCommon)
	if err != nil {
		return "", err
	}

	if !os.SameFile(commonInfo, primaryInfo) {
		return "", fmt.Errorf("primary Git worktree does not share the repository common directory: %s", primary)
	}

	return primary, nil
}

func envrc(worktree string) string {
	return filepath.Join(worktree, ".envrc")
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
