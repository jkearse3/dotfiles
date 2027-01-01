// Package bookmark creates independent local backups of remote bookmarks.
package bookmark

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	"github.com/jkearse3/dotfiles/packages/go-jj/revset"
)

// Backup fetches the bookmark name from remote and gives its revision there a local
// bookmark, which it returns. The new bookmark is named after the time now, and no remote
// tracks it.
//
// Revisions that only the remote has are duplicated, so that the backup keeps them when
// their changes are rewritten. Those are the ones that the local bookmark lacks, or
// without one the ones that trunk() lacks.
func Backup(dir, name, remote string, now time.Time) (string, error) {
	if name == "" {
		return "", errors.New("bookmark must not be empty")
	}
	if remote == "" {
		return "", errors.New("remote must not be empty")
	}

	if _, err := run(dir, "git", "fetch", "--remote", revset.Exact(remote), "--branch", revset.Exact(name)); err != nil {
		return "", err
	}

	local, err := targetOf(dir, name, "")
	if err != nil {
		return "", err
	}
	target, err := targetOf(dir, name, remote)
	if err != nil {
		return "", err
	}
	if target == "" {
		return "", fmt.Errorf("bookmark %s@%s does not exist", name, remote)
	}
	if local == "" {
		if local, err = revset.One(dir, "trunk()", "commit_id", "--ignore-working-copy"); err != nil {
			return "", fmt.Errorf("could not find trunk(): %w", err)
		}
	}

	backup := "backup-" + now.UTC().Format("20060102T150405Z") + "/" + name
	if err := checkIsFree(dir, backup); err != nil {
		return "", err
	}

	if target, err = duplicate(dir, local, target); err != nil {
		return "", err
	}
	if _, err := run(dir, "bookmark", "create", revset.Symbol(backup), "-r", target); err != nil {
		return "", err
	}
	if _, err := run(dir, "bookmark", "untrack", revset.Exact(backup), "--remote", revset.Exact(remote)); err != nil {
		return "", fmt.Errorf("created backup %s, but could not untrack its remote counterpart; the backup was preserved: %w", backup, err)
	}

	return backup, nil
}

// run runs jj without a snapshot of the working copy, which a backup does not need.
func run(dir string, args ...string) (string, error) {
	return jj.Run(dir, append(args, "--quiet", "--ignore-working-copy")...)
}

// targetOf returns the ID of the commit that the bookmark name is at, locally or on
// remote. It is "" without that bookmark.
func targetOf(dir, name, remote string) (string, error) {
	label, isWanted, args := name, "!remote", []string{"bookmark", "list", revset.Exact(name)}
	if remote != "" {
		label, isWanted, args = name+"@"+remote, "remote", append(args, "--remote", revset.Exact(remote))
	}

	output, err := run(dir, append(args, "-T", `if(`+isWanted+`, if(conflict, "conflict", normal_target.commit_id()) ++ "\n")`)...)
	target := strings.TrimSpace(output)
	switch {
	case err != nil:
		return "", err
	case target == "conflict":
		return "", fmt.Errorf("bookmark %s is conflicted", label)
	case target != "" && !isCommitID(target):
		return "", fmt.Errorf("bookmark %s has an invalid target", label)
	default:
		return target, nil
	}
}

var isCommitID = regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString

// checkIsFree fails when a bookmark has the name, here or on any remote.
func checkIsFree(dir, name string) error {
	existing, err := run(dir, "bookmark", "list", revset.Exact(name), "--all-remotes", "-T", `name ++ "\n"`)
	if err != nil {
		return err
	}
	if existing != "" {
		return fmt.Errorf("bookmark %s already exists", name)
	}

	return nil
}

// duplicate duplicates the ancestors of the commit target that are none of base, and
// returns the commit that then stands for target. That is target itself without any.
func duplicate(dir, base, target string) (string, error) {
	missing := base + ".." + target
	originals, err := revset.Each(dir, missing, "commit_id", "--ignore-working-copy")
	if err != nil {
		return "", err
	}
	if len(originals) == 0 {
		return target, nil
	}

	before, err := run(dir, "op", "log", "--no-graph", "--limit", "1", "-T", "id")
	if err != nil {
		return "", err
	}
	if _, err := run(dir, "duplicate", "-r", missing); err != nil {
		return "", err
	}

	added := fmt.Sprintf("visible() ~ at_operation(%s, visible())", before)
	copies, err := revset.Each(dir, added, "commit_id", "--ignore-working-copy")
	if err != nil {
		return "", err
	}
	if len(copies) != len(originals) {
		return "", errors.New("another repository operation raced with revision duplication")
	}

	tip, err := revset.One(dir, "heads("+added+")", "commit_id", "--ignore-working-copy")
	if errors.Is(err, revset.ErrNotOne) {
		return "", errors.New("duplicated revisions did not produce one branch tip")
	}

	return tip, err
}

// Everywhere returns present bookmark names from all remotes and the local repository.
func Everywhere(dir string) ([]string, error) {
	output, err := jj.Run(dir, "bookmark", "list", "--ignore-working-copy", "--all-remotes", "-T", `if(present, json(name) ++ "\n")`)
	if err != nil {
		return nil, err
	}
	names, err := jj.Decode[string](output)
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}
