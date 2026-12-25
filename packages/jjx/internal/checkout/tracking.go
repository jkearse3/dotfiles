package checkout

import (
	"errors"
	"fmt"
	"strings"

	git "github.com/jkearse3/dotfiles/packages/go-git"
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
)

// remoteBookmark is a bookmark on a remote.
type remoteBookmark struct {
	name, remote string
}

func (b remoteBookmark) String() string { return b.name + "@" + b.remote }

// defaultBookmark returns the default branch of the remote of c, from what Git has
// recorded of it. It is empty when Git has it for no remote, or for several without
// origin.
func (c checkout) defaultBookmark() (remoteBookmark, error) {
	bookmark, err := c.recordedDefault()
	if err != nil {
		return remoteBookmark{}, fmt.Errorf("could not determine default remote bookmark: %w", err)
	}

	return bookmark, nil
}

func (c checkout) recordedDefault() (remoteBookmark, error) {
	remotes, err := git.Run(c.root, "remote")
	if err != nil {
		return remoteBookmark{}, err
	}

	var found []remoteBookmark
	for remote := range strings.FieldsSeq(string(remotes)) {
		folder := "refs/remotes/" + remote + "/"
		ref, err := git.Path(c.root, "symbolic-ref", "--quiet", folder+"HEAD")
		if exit, ok := errors.AsType[*git.ExitError](err); ok && exit.Code == 1 {
			continue // Git has not recorded it.
		}
		if err != nil {
			return remoteBookmark{}, err
		}

		name, ok := strings.CutPrefix(ref, folder)
		if !ok || name == "" {
			return remoteBookmark{}, fmt.Errorf("git returned an unexpected remote HEAD for %s: %s", remote, ref)
		}

		bookmark := remoteBookmark{name, remote}
		if remote == "origin" {
			return bookmark, nil
		}
		found = append(found, bookmark)
	}

	if len(found) != 1 {
		return remoteBookmark{}, nil
	}

	return found[0], nil
}

// trackDefault has the local bookmark follow the default branch of the remote, which jj
// git init does not do.
func (c checkout) trackDefault() error {
	bookmark, err := c.defaultBookmark()
	if bookmark == (remoteBookmark{}) || err != nil {
		return err
	}

	_, err = jj.Run(c.root, "bookmark", "track", "--ignore-working-copy",
		revset.Exact(bookmark.name), "--remote", revset.Exact(bookmark.remote))
	if err != nil {
		return fmt.Errorf("could not track default remote bookmark %s: %w", bookmark, err)
	}

	return nil
}
