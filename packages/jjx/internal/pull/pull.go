// Package pull fetches, and moves unpushed work onto the newest version of what it is on.
package pull

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/revset"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/terminal"
)

// Pull fetches from the remotes that trunk() and the unpushed stacks below the working
// copy of dir are on, and then rebases each stack. jj runs with the streams, and say gets
// what Pull does with each stack.
//
// Nothing is fetched when what a stack is on cannot be told, and no stack is rebased when
// one of them cannot be placed. Pushed commits never change, and a stack that rewrites
// some stays where it is. The fetch itself moves work off commits that a remote dropped.
func Pull(dir string, streams terminal.Streams, say func(string)) error {
	stacks, err := findStacks(dir)
	if err != nil {
		return err
	}
	remotes, err := remotesOf(dir, stacks)
	if err != nil {
		return err
	}

	fetch := []string{"jj", "git", "fetch"} // Without a remote, jj has its own default.
	for _, remote := range remotes {
		fetch = append(fetch, "--remote", revset.Exact(remote))
	}
	if err := streams.Run(dir, fetch...); err != nil {
		return err
	}

	moves, err := planMoves(dir, stacks)
	if err != nil {
		return err
	}

	for _, s := range stacks {
		if len(s.rewrites) == 0 {
			continue
		}

		change, err := shortID(dir, s.root)
		if err != nil {
			return err
		}
		say(change + " rewrites pushed commits of " + labels(s.rewrites) + "; leaving it in place")
	}

	for _, m := range moves {
		say("Rebasing " + m.change + " onto " + m.label)
		if err := streams.Run(dir, "jj", "rebase", "--skip-emptied", "-s", m.root, "-d", m.destination); err != nil {
			return err
		}
	}

	return nil
}

// stack is the unpushed work on one base, as it was before the fetch.
type stack struct {
	// root is the change ID of its first commit. A fetch can rewrite that commit.
	root string
	// rewrites are the bookmarks with an older version of one of its changes, such as an
	// amended commit of a pull request. Such a stack stays in place, as it would end up on
	// its own older version, and has neither base nor follows.
	rewrites []bookmark
	// tips are the IDs of the commits that rewrites are on, in the same order.
	tips []string
	// base is the ID of the commit that root is on.
	base string
	// follows are the bookmarks that the stack moves with, or none when it is on trunk().
	follows []bookmark
}

// bookmark is a bookmark on a remote.
type bookmark struct {
	name, remote string
}

func (b bookmark) label() string  { return b.name + "@" + b.remote }
func (b bookmark) revset() string { return revset.RemoteBookmark(b.name, b.remote) }

func labels(bookmarks []bookmark) string {
	names := make([]string, len(bookmarks))
	for i, b := range bookmarks {
		names[i] = b.label()
	}

	return strings.Join(names, ", ")
}

// findStacks returns the unpushed stacks below the working copy that are not on trunk().
func findStacks(dir string) ([]stack, error) {
	pushed, err := pushedVersions(dir)
	if err != nil {
		return nil, err
	}
	roots, err := revset.Each(dir, "roots(((trunk()..@) & mutable()) ~ ::remote_bookmarks())", "change_id")
	if err != nil {
		return nil, err
	}

	var stacks []stack
	for _, root := range roots {
		s, err := newStack(dir, root, pushed)
		if err != nil {
			return nil, err
		}

		stacks = append(stacks, s)
	}

	return stacks, nil
}

// pushedVersions returns the commit IDs that remotes have for each change that is not in
// trunk(), by its ID.
func pushedVersions(dir string) (map[string][]string, error) {
	lines, err := revset.Each(dir, "mutable() & ::remote_bookmarks()", `change_id ++ " " ++ commit_id`)
	if err != nil {
		return nil, err
	}

	versions := map[string][]string{}
	for _, line := range lines {
		change, commit, _ := strings.Cut(line, " ")
		versions[change] = append(versions[change], commit)
	}

	return versions, nil
}

func newStack(dir, root string, pushed map[string][]string) (stack, error) {
	rewrites, err := rewrittenBy(dir, root, pushed)
	if err != nil {
		return stack{}, err
	}
	if len(rewrites) > 0 {
		tips, err := commitsAt(dir, rewrites)
		return stack{
			root:     root,
			rewrites: rewrites,
			tips:     tips,
		}, err
	}

	change, err := shortID(dir, root)
	if err != nil {
		return stack{}, err
	}
	base, err := revset.One(dir, root+"-", "commit_id")
	if errors.Is(err, revset.ErrNotOne) {
		return stack{}, fmt.Errorf("%s is a merge of several bases; rebase it by hand", change)
	}
	if err != nil {
		return stack{}, err
	}

	s := stack{
		root: root,
		base: base,
	}
	if isOnTrunk, err := contains(dir, "::trunk()", base); isOnTrunk || err != nil {
		return s, err
	}

	// The bookmarks at the base, or else those above it.
	for _, at := range []string{base, "remote_bookmarks() & " + base + "::"} {
		if s.follows, err = bookmarksAt(dir, at); len(s.follows) > 0 || err != nil {
			return s, err
		}
	}

	below, err := revset.One(dir, base, "change_id.short()")
	if err != nil {
		return stack{}, err
	}

	return stack{}, fmt.Errorf("%s sits on %s, which is on neither trunk() nor a remote bookmark; rebase it by hand", change, below)
}

// rewrittenBy returns the bookmarks that hold an older version of a change in the stack of
// root. As nothing in the stack is pushed, that is any pushed version of its changes.
func rewrittenBy(dir, root string, pushed map[string][]string) ([]bookmark, error) {
	changes, err := revset.Each(dir, root+"::", "change_id")
	if err != nil {
		return nil, err
	}

	var older []string
	for _, change := range changes {
		older = append(older, pushed[change]...)
	}
	if len(older) == 0 {
		return nil, nil
	}

	return bookmarksAt(dir, "remote_bookmarks() & ("+strings.Join(older, " | ")+")::")
}

// remotesOf returns the remotes with a bookmark on trunk(), or one that a stack follows or
// rewrites.
func remotesOf(dir string, stacks []stack) ([]string, error) {
	bookmarks, err := bookmarksAt(dir, "trunk()")
	if err != nil {
		return nil, err
	}

	for _, s := range stacks {
		bookmarks = slices.Concat(bookmarks, s.rewrites, s.follows)
	}

	var remotes []string
	for _, b := range bookmarks {
		if !slices.Contains(remotes, b.remote) {
			remotes = append(remotes, b.remote)
		}
	}

	return remotes, nil
}

// move is a rebase of a commit and its descendants.
type move struct {
	// root is the change ID of the commit, and change its short one.
	root, change string
	// destination is the ID of the commit to rebase onto, and label what leads to it.
	destination, label string
}

// planMoves returns the moves that bring the stacks up to date after the fetch. When some
// have no place to go, the error names all of those.
func planMoves(dir string, stacks []stack) ([]move, error) {
	var moves []move
	var problems []string
	for _, s := range stacks {
		change, err := shortID(dir, s.root)
		if err != nil {
			return nil, err
		}

		m, err := planMove(dir, s, change)
		if problem, ok := errors.AsType[unplaceable](err); ok {
			problems = append(problems, string(problem))
			continue
		}
		if err != nil {
			return nil, err
		}
		if m.destination != "" && m.destination != s.base {
			moves = append(moves, m)
		}
	}
	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}

	return moves, nil
}

// unplaceable is why a stack has no place to go.
type unplaceable string

func (u unplaceable) Error() string { return string(u) }

// planMove returns the move of s, whose root has the short ID change. It has no
// destination when s rewrites pushed commits. The error is an unplaceable when s has none.
func planMove(dir string, s stack, change string) (move, error) {
	if len(s.rewrites) > 0 {
		return move{}, checkUnmoved(dir, s, change)
	}

	isPushed, err := contains(dir, "::remote_bookmarks()", s.root)
	if err != nil {
		return move{}, err
	}
	if isPushed {
		return move{}, unplaceable(change + " is now on a remote bookmark; not rebasing it")
	}

	destination, label, err := newBase(dir, s)
	if problem, ok := errors.AsType[unplaceable](err); ok {
		return move{}, unplaceable(change + ": " + string(problem))
	}

	return move{
		root:        s.root,
		change:      change,
		destination: destination,
		label:       label,
	}, err
}

// checkUnmoved fails when the fetch changed a bookmark that s rewrites commits of.
func checkUnmoved(dir string, s stack, change string) error {
	tips, err := commitsAt(dir, s.rewrites)
	if err != nil {
		return err
	}

	var moved []bookmark
	for i, b := range s.rewrites {
		if tips[i] != s.tips[i] {
			moved = append(moved, b)
		}
	}
	if len(moved) > 0 {
		return unplaceable(fmt.Sprintf(
			"%s rewrites pushed commits of %s, which changed on the remote since; rebase it by hand", change, labels(moved)))
	}

	return nil
}

// newBase returns the ID of the commit that s belongs on now, and what leads to it: the
// bookmarks it follows that still contain its base, or trunk().
func newBase(dir string, s stack) (commit, label string, err error) {
	tips := map[string][]bookmark{}
	for _, b := range s.follows {
		tip, err := commitAt(dir, b.revset())
		if err != nil {
			return "", "", err
		}
		if tip == "" {
			continue
		}

		isAbove, err := contains(dir, "::"+tip, s.base)
		if err != nil {
			return "", "", err
		}
		if isAbove {
			tips[tip] = append(tips[tip], b)
		}
	}

	var choices []string
	for tip, bookmarks := range tips {
		commit, label = tip, labels(bookmarks)
		choices = append(choices, label)
	}
	if len(tips) == 1 {
		return commit, label, nil
	}
	if len(tips) > 1 {
		slices.Sort(choices)
		return "", "", unplaceable("several branches contain its base at different tips (" + strings.Join(choices, "; ") + "); " + byHand)
	}

	isOnTrunk, err := contains(dir, "::trunk()", s.base)
	if err != nil {
		return "", "", err
	}
	if !isOnTrunk && len(s.follows) > 0 {
		return "", "", unplaceable(labels(s.follows) + " no longer contains its base, which is not on trunk(); " + byHand)
	}

	trunk, err := commitAt(dir, "trunk()")
	if err == nil && trunk == "" {
		err = unplaceable("trunk() is missing")
	}

	return trunk, "trunk()", err
}

const byHand = "rebase it by hand with jj rebase -s <change> -d <bookmark>"

// bookmarksAt returns the remote bookmarks on the revisions in revset, without those of
// the remote git, which is jj's name for the local repository.
func bookmarksAt(dir, at string) ([]bookmark, error) {
	output, err := jj.Run(dir, "log", "--no-graph", "-r", at,
		"-T", `remote_bookmarks.map(|b| "[" ++ json(b.name()) ++ "," ++ json(b.remote()) ++ "]\n").join("")`)
	if err != nil {
		return nil, err
	}
	listed, err := jj.Decode[[2]string](output)
	if err != nil {
		return nil, err
	}

	var bookmarks []bookmark
	for _, names := range listed {
		b := bookmark{
			name:   names[0],
			remote: names[1],
		}
		if b.remote != "git" && !slices.Contains(bookmarks, b) {
			bookmarks = append(bookmarks, b)
		}
	}

	return bookmarks, nil
}

// commitsAt returns the ID of the commit that each of the bookmarks is on, or "" for one
// that is gone.
func commitsAt(dir string, bookmarks []bookmark) ([]string, error) {
	commits := make([]string, len(bookmarks))
	for i, b := range bookmarks {
		commit, err := commitAt(dir, b.revset())
		if err != nil {
			return nil, err
		}

		commits[i] = commit
	}

	return commits, nil
}

// commitAt returns the ID of the only commit in at, or "" when it is empty.
func commitAt(dir, at string) (string, error) {
	commits, err := revset.Each(dir, at, "commit_id")
	switch {
	case err != nil || len(commits) == 0:
		return "", err
	case len(commits) > 1:
		return "", fmt.Errorf("revset selects several commits: %s", at)
	default:
		return commits[0], nil
	}
}

// contains tells whether the revset set has the revision.
func contains(dir, set, revision string) (bool, error) {
	isEmpty, err := revset.IsEmpty(dir, revision+" & "+set)
	return !isEmpty && err == nil, err
}

// shortID returns the short ID of a change. A fetch can make the change divergent, by
// bringing in a commit on its older, pushed version.
func shortID(dir, change string) (string, error) {
	ids, err := revset.Each(dir, "change_id("+change+")", "change_id.short()")
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", fmt.Errorf("jj has no change %s any more", change)
	}

	return ids[0], nil
}
