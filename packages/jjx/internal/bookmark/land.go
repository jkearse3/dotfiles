package bookmark

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
)

// Landing is a move of a bookmark to the end of a stack that starts on it.
type Landing struct {
	// Onto is the name of the bookmark.
	Onto string
	// ChangeID is the short one of the revision that it moves to.
	ChangeID string
	// Passed are the names of the other bookmarks on the stack, in its order.
	Passed []string

	from, to string // The commits.
}

// PlanLanding returns the move of the local bookmark onto to the only revision in target.
// That has to descend from the bookmark by first parents alone, without a merge between.
func PlanLanding(dir, target, onto string) (Landing, error) {
	changeID, err := one(dir, target, "change_id.short()")
	if err != nil {
		return Landing{}, err
	}

	names, err := Local(dir)
	if err != nil {
		return Landing{}, err
	}
	if !slices.Contains(names, onto) {
		return Landing{}, fmt.Errorf("not a local bookmark: %s", onto)
	}

	from, err := one(dir, revset.Bookmark(onto), "commit_id")
	if err != nil {
		return Landing{}, err
	}
	to, err := one(dir, target, "commit_id")
	if err != nil {
		return Landing{}, err
	}
	if from == to {
		return Landing{}, fmt.Errorf("%s already points to %s", onto, target)
	}

	isUnrelated, err := revset.IsEmpty(dir, from+" & ::"+to)
	if err != nil {
		return Landing{}, err
	}
	if isUnrelated {
		return Landing{}, fmt.Errorf("%s is not a descendant of %s", target, onto)
	}

	stack := from + ".." + to
	for _, refused := range []struct{ revset, reason string }{
		{"(" + stack + ") ~ first_ancestors(" + to + ")", "revisions to land do not form a first-parent stack"},
		{"(" + stack + ") & merges()", "the landed range contains a merge revision"},
	} {
		isEmpty, err := revset.IsEmpty(dir, refused.revset)
		if err != nil {
			return Landing{}, err
		}
		if !isEmpty {
			return Landing{}, errors.New(refused.reason)
		}
	}

	passed, err := namesAt(dir, stack, "--reversed")
	if err != nil {
		return Landing{}, err
	}

	return Landing{
		Onto:     onto,
		ChangeID: changeID,
		Passed:   slices.DeleteFunc(passed, func(name string) bool { return name == onto }),
		from:     from,
		to:       to,
	}, nil
}

// one returns field for the only revision in target.
func one(dir, target, field string) (string, error) {
	return revset.One(dir, "exactly(("+target+"), 1)", field)
}

// Land moves the bookmark, and then deletes those it passes, or with forget has jj forget
// them. When that fails it moves the bookmark back.
func Land(dir string, landing Landing, forget bool) error {
	if err := move(dir, landing.Onto, landing.to); err != nil {
		return err
	}
	if len(landing.Passed) == 0 {
		return nil
	}

	args := []string{"bookmark", "delete", "--"}
	if forget {
		args[1] = "forget"
	}
	for _, name := range landing.Passed {
		args = append(args, revset.Exact(name))
	}

	if _, err := jj.Run(dir, args...); err != nil {
		if rollbackErr := move(dir, landing.Onto, landing.from, "--allow-backwards"); rollbackErr != nil {
			return fmt.Errorf("bookmark cleanup failed after moving %s: %w; rollback also failed: %w", landing.Onto, err, rollbackErr)
		}

		return fmt.Errorf("bookmark cleanup failed after moving %s; restored its original target: %w", landing.Onto, err)
	}

	return nil
}

func move(dir, name, commit string, options ...string) error {
	_, err := jj.Run(dir, append([]string{"bookmark", "move", revset.Exact(name), "--to", commit}, options...)...)
	return err
}

// AdvanceTarget returns the revset that jj bookmark advance moves bookmarks to.
func AdvanceTarget(dir string) (string, error) {
	output, err := jj.Run(dir, "config", "get", "revsets.bookmark-advance-to")
	if err != nil {
		return "", err
	}

	target := strings.TrimSuffix(output, "\n")
	if target == "" || strings.Contains(target, "\n") {
		return "", errors.New("revsets.bookmark-advance-to must be a one-line revset")
	}

	return target, nil
}

// OnTrunk returns the only local bookmark with the name of one on trunk(). It can itself
// be ahead of trunk(), which follows the remote.
func OnTrunk(dir string) (string, error) {
	output, err := jj.Run(dir, "log", "--no-graph", "-r", "trunk()",
		"-T", `local_bookmarks.map(|b| json(b.name()) ++ "\n").join("") ++ remote_bookmarks.map(|b| json(b.name()) ++ "\n").join("")`)
	if err != nil {
		return "", err
	}

	onTrunk, err := jj.Decode[string](output)
	if err != nil {
		return "", err
	}
	local, err := Local(dir)
	if err != nil {
		return "", err
	}

	var found, candidates []string
	for _, name := range onTrunk {
		if slices.Contains(found, name) {
			continue
		}

		found = append(found, name)
		if slices.Contains(local, name) {
			candidates = append(candidates, name)
		}
	}

	switch {
	case len(candidates) == 1:
		return candidates[0], nil
	case len(candidates) > 1:
		return "", fmt.Errorf("several local bookmarks match trunk(): %s; pass --onto BOOKMARK", strings.Join(candidates, ", "))
	case len(found) > 0:
		return "", fmt.Errorf("no local bookmark matches the bookmarks on trunk(): %s; pass --onto BOOKMARK", strings.Join(found, ", "))
	default:
		return "", errors.New("no local bookmark matches the bookmarks on trunk(); pass --onto BOOKMARK")
	}
}
