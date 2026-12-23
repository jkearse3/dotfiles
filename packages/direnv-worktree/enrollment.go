package main

import (
	"errors"
	"fmt"

	git "github.com/jkearse3/dotfiles/packages/go-git"
)

// enrollmentKey is the repository-local Git setting that opts a repository in.
// Its linked worktrees share it.
const enrollmentKey = "direnv.worktreeAutoAllow"

// enable opts the repository of the directory dir in, once its primary worktree
// has an environment new worktrees can be compared with, and returns that worktree.
func enable(dir string) (primary string, err error) {
	checkout, err := git.WorktreeRoot(dir)
	if err != nil {
		return "", err
	}

	primary, err = primaryCheckout(checkout)
	if err != nil {
		return "", err
	}

	if err := requireEvaluable(primary); err != nil {
		return "", err
	}

	if _, err := git.Run(primary, "config", "--local", "--type=bool", enrollmentKey, "true"); err != nil {
		return "", fmt.Errorf("could not enable repository-local worktree preparation: %w", err)
	}

	return primary, nil
}

// disable opts the repository of the directory dir out, and succeeds when it
// already was. Worktrees that direnv already authorized stay so.
func disable(dir string) error {
	checkout, err := git.WorktreeRoot(dir)
	if err != nil {
		return err
	}

	_, err = git.Run(checkout, "config", "--local", "--unset-all", enrollmentKey)
	const notSet = 5
	if exit, ok := errors.AsType[*git.ExitError](err); ok && exit.Code == notSet {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not disable repository-local worktree preparation: %w", err)
	}

	return nil
}

// isEnrolled reports whether checkout's repository opted in. A value Git cannot
// read as a boolean counts as not opted in.
func isEnrolled(checkout string) bool {
	output, err := git.Run(checkout, "config", "--local", "--type=bool", "--get", enrollmentKey)
	return err == nil && string(output) == "true\n"
}
