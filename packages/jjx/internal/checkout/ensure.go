package checkout

import (
	"fmt"
	"os"
	"path/filepath"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	jjcheckout "github.com/jkearse3/dotfiles/packages/go-jj-checkout"
)

// Ensure gives the Git checkout that the folder dir is in a jj workspace, unless it has a
// compatible one, and returns its root. It fails rather than replace an incompatible one.
//
// Where the workspace has a repository of its own, that gets the author and the signing
// that Git has for the checkout. A new repository also tracks the default bookmark of its
// remote. When that fails, warn gets the error.
func Ensure(dir string, warn func(error)) (string, error) {
	s, err := inspect(dir)
	if err != nil {
		return "", err
	}

	isNew := false
	switch s.need {
	case nothingShared:
		return s.Root, nil // The checkout that has the repository gets the settings.
	case nothing:
	case marker:
		err = s.mark()
	case repair:
		err = s.repair()
	case workspace:
		isNew = true
		err = s.initialize()
	}
	if err != nil {
		return "", err
	}

	if err := s.mirrorIdentity(isNew); err != nil {
		return "", err
	}
	if isNew {
		if err := s.trackDefault(); err != nil {
			warn(err)
		}
	}

	return s.Root, nil
}

// Describe returns what Ensure would do, in words. It changes nothing.
func Describe(dir string, warn func(error)) (string, error) {
	s, err := inspect(dir)
	if err != nil {
		return "", err
	}

	var text string
	switch s.need {
	case nothingShared:
		return fmt.Sprintf("no changes: jj workspace at %s shares the jj repository backed by %s", s.Root, s.SharedBackend), nil
	case nothing:
		text = "compatible jj workspace at " + s.Root
	case marker:
		text = "would create linked-worktree identity marker " + s.markerPath()
	case repair:
		text = fmt.Sprintf("would repair eligible stale jj target from %s to %s; post-write validation not run", s.stale, s.GitDir)
	case workspace:
		text = "would initialize colocated jj workspace at " + s.Root
		if !s.IsPrimary {
			text = fmt.Sprintf("would initialize linked jj workspace at %s using %s", s.Root, s.GitDir)
		}
	}

	mirrored, err := s.identityToMirror()
	if err != nil {
		return "", err
	}
	if mirrored != nil {
		text += "; would mirror jj commit identity " + mirrored.String()
	} else if s.need == nothing {
		text = "no changes: " + text
	}

	if s.need == workspace {
		bookmark, err := s.defaultBookmark()
		if err != nil {
			warn(err)
		}
		if bookmark != (remoteBookmark{}) {
			text += "; would track default remote bookmark " + bookmark.String()
		}
	}

	return text, nil
}

// AddedRoot returns the root of the workspace that the folder dir is in, which jj
// workspace add has to have created.
func AddedRoot(dir string) (string, error) {
	s, err := inspect(dir)
	if err != nil {
		return "", err
	}
	if s.need != nothingShared {
		return "", fmt.Errorf("%s is not a workspace created by jj workspace add", s.Root)
	}

	return s.Root, nil
}

type checkout struct{ jjcheckout.Checkout }

// need is what a checkout lacks to be compatible.
type need int

const (
	nothing       need = iota
	nothingShared      // Nothing either, but the repository is that of another workspace.
	workspace          // It has no .jj.
	marker             // It is a linked worktree without the marker.
	repair             // Its repository moved, and jj still has the old path.
)

// state is a checkout and what it needs.
type state struct {
	checkout
	need need
	// stale is the old path when it needs repair.
	stale string
}

// inspect returns the state of the checkout that the folder dir is in. It fails when
// Ensure would refuse to touch it.
func inspect(dir string) (state, error) {
	found, err := jjcheckout.Inspect(dir)
	if err != nil {
		return state{}, err
	}
	c := checkout{found}
	s := state{checkout: c}
	if !c.HasJJ {
		s.need = workspace
		return s, nil
	}
	if c.SharedBackend != "" {
		s.need = nothingShared
		return s, nil
	}
	if c.CheckJJ() != nil {
		s.need = repair
		s.stale, err = c.staleTarget()

		return s, err
	}

	if !c.IsPrimary {
		isMarked, err := c.isMarked()
		if err != nil {
			return state{}, err
		}
		if !isMarked {
			s.need = marker
		}
	}

	return s, nil
}

func (c checkout) jjDir() string { return filepath.Join(c.Root, ".jj") }

// initialize creates the workspace of c. When that fails, it leaves no .jj.
func (c checkout) initialize() error {
	repository := "--colocate"
	if !c.IsPrimary {
		repository = "--git-repo=" + c.GitDir
	}

	_, err := jj.Run(c.Root, "git", "init", repository, ".")
	if err == nil {
		err = c.Recheck()
	}
	if err == nil && !c.IsPrimary {
		err = c.mark()
	}
	if err == nil {
		return nil
	}

	err = fmt.Errorf("could not initialize jj repository: %w", err)
	if cleanupErr := os.RemoveAll(c.jjDir()); cleanupErr != nil {
		return fmt.Errorf("%w; cleanup failed: %w", err, cleanupErr)
	}

	return err
}
