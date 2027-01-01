// Package bookmark finds, backs up, and lands jj bookmarks.
package bookmark

import (
	"slices"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

// At returns the names of the local bookmarks on the revisions in revset, in the order of
// jj log.
func At(dir, revset string) ([]string, error) {
	return namesAt(dir, revset, "--ignore-working-copy")
}

func namesAt(dir, revset string, options ...string) ([]string, error) {
	args := []string{"log", "--no-graph", "-r", revset, "-T", `local_bookmarks.map(|b| json(b.name()) ++ "\n").join("")`}
	output, err := jj.Run(dir, append(args, options...)...)
	if err != nil {
		return nil, err
	}

	return jj.Decode[string](output)
}

// Local returns the names of the local bookmarks.
func Local(dir string) ([]string, error) {
	return list(dir, "!remote && present", "--ignore-working-copy")
}

// Everywhere returns the names of the local bookmarks and of those on remotes.
func Everywhere(dir string) ([]string, error) {
	names, err := list(dir, "present", "--ignore-working-copy", "--all-remotes")
	slices.Sort(names)

	return slices.Compact(names), err
}

// list returns the names of the bookmarks for which condition, a template, is true.
func list(dir, condition string, options ...string) ([]string, error) {
	args := []string{"bookmark", "list", "-T", "if(" + condition + `, json(name) ++ "\n")`}
	output, err := jj.Run(dir, append(args, options...)...)
	if err != nil {
		return nil, err
	}

	return jj.Decode[string](output)
}
