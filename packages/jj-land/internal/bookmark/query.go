// Package bookmark plans and lands local jj stacks.
package bookmark

import (
	jj "github.com/jkearse3/dotfiles/packages/go-jj"
)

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
	output, err := jj.Run(dir, "bookmark", "list", "--ignore-working-copy", "-T", `if(!remote && present, json(name) ++ "\n")`)
	if err != nil {
		return nil, err
	}
	return jj.Decode[string](output)
}
