// Package bookmark finds, backs up, and lands jj bookmarks.
package bookmark

import (
	"errors"
	"fmt"
	"slices"
	"strings"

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

// Current returns the name of the bookmark nearest to the working copy: the first one that
// descends from it, or else the last one before it. It is "" when there is none.
func Current(dir string) (string, error) {
	for _, side := range []struct{ name, revset string }{
		{"descendant", "roots(@:: & bookmarks())"},
		{"ancestor", "heads(::@ & bookmarks())"},
	} {
		names, err := At(dir, side.revset)
		if err != nil {
			return "", err
		}

		switch len(names) {
		case 0:
		case 1:
			return names[0], nil
		default:
			return "", severalError(side.name+" bookmarks", names)
		}
	}

	return "", nil
}

// Trunk returns the name of the only bookmark on trunk().
func Trunk(dir string) (string, error) {
	names, err := At(dir, "trunk()")
	switch {
	case err != nil:
		return "", err
	case len(names) == 0:
		return "", errors.New("no trunk bookmark found")
	case len(names) > 1:
		return "", severalError("trunk bookmarks", names)
	default:
		return names[0], nil
	}
}

// Stack returns the names of the bookmarks from the parent of the working copy down to
// trunk(), those on one revision together. The last ones are on trunk().
func Stack(dir string) ([][]string, error) {
	trunk, err := Trunk(dir)
	if err != nil {
		return nil, err
	}

	output, err := jj.Run(dir, "log", "--ignore-working-copy", "--no-graph",
		"-r", "first_ancestors(@) & (trunk()..@ | trunk()) & bookmarks() ~ @",
		"-T", `"[" ++ local_bookmarks.map(|b| json(b.name())).join(",") ++ "]\n"`)
	if err != nil {
		return nil, err
	}

	stack, err := jj.Decode[[]string](output)
	if err != nil {
		return nil, err
	}

	// trunk() can be off the first parents, and is left out when the working copy is on it.
	if !slices.ContainsFunc(stack, func(names []string) bool { return slices.Contains(names, trunk) }) {
		stack = append(stack, []string{trunk})
	}

	return stack, nil
}

// Previous returns the name of the bookmark that the current one is stacked on, or of the
// one on trunk() when nothing is between them.
func Previous(dir string) (string, error) {
	stack, err := Stack(dir)
	if err != nil {
		return "", err
	}

	names := stack[min(1, len(stack)-1)]
	if len(names) > 1 {
		return "", severalError("bookmarks", names)
	}

	return names[0], nil
}

// Local returns the names of the local bookmarks.
func Local(dir string) ([]string, error) {
	return list(dir, "!remote && present", "--ignore-working-copy")
}

// LocalOrDeleted returns the names of the local bookmarks, and of those that are deleted
// but still on a remote, from which a push deletes them. The user picks from them, so jj
// first takes in what Git has changed.
func LocalOrDeleted(dir string) ([]string, error) {
	return list(dir, "!remote")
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

// Details is a local bookmark with what helps the user to tell it from others.
type Details struct {
	Name string
	// ChangeID and CommitID are short, and Summary is the first line of the description.
	// They say so when the bookmark is conflicted or deleted.
	ChangeID, CommitID, Summary string
}

// ListDetails returns the bookmarks of LocalOrDeleted with their details.
func ListDetails(dir string) ([]Details, error) {
	output, err := jj.Run(dir, "bookmark", "list", "-T", `if(!remote, "[" ++ json(name) ++ "," ++ if(!present,
		'"deleted","deleted","deleted bookmark"',
		if(conflict, '"conflicted","conflicted","conflicted bookmark"',
			json(normal_target.change_id().short(8)) ++ "," ++ json(normal_target.commit_id().short(8)) ++ "," ++
			json(normal_target.description().first_line()))) ++ "]\n")`)
	if err != nil {
		return nil, err
	}
	rows, err := jj.Decode[[4]string](output)
	if err != nil {
		return nil, err
	}

	bookmarks := make([]Details, len(rows))
	for i, row := range rows {
		bookmarks[i] = Details{
			Name:     row[0],
			ChangeID: row[1],
			CommitID: row[2],
			Summary:  row[3],
		}
	}

	return bookmarks, nil
}

func severalError(what string, names []string) error {
	return fmt.Errorf("multiple %s found:\n%s", what, strings.Join(names, "\n"))
}
