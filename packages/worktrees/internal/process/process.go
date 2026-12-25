// Package process finds the programs that work in a folder, whichever terminal app
// started them, if any.
package process

import (
	"cmp"
	"fmt"
	"os"
	"slices"

	lsof "github.com/jkearse3/dotfiles/packages/go-lsof"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// Process is a running program.
type Process struct {
	PID int `json:"pid"`
	// Command is the name of its program. Its arguments could have secrets.
	Command string `json:"command"`
	// Dir is its working directory.
	Dir string `json:"cwd"`
}

// In returns, for each of folders, the processes that have their working directory in
// it, in the order of their IDs. One that only has a file open there does not count, and
// neither does this process with those that started it, such as the user's shell.
func In(folders []string) (map[string][]Process, error) {
	if len(folders) == 0 {
		return nil, nil
	}

	running, err := lsof.List("cwd")
	if err != nil {
		return nil, fmt.Errorf("could not list running programs with %w", err)
	}

	slices.SortFunc(running, func(a, b lsof.Process) int { return cmp.Compare(a.PID, b.PID) })
	callers := chain(os.Getpid(), running)

	found := map[string][]Process{}
	for _, folder := range folders {
		root := realpath.Resolve(folder)
		for _, p := range running {
			for _, file := range p.Files {
				if worktree.Contains(root, file.Path) && !callers[p.PID] {
					found[folder] = append(found[folder], Process{p.PID, p.Command, file.Path})
				}
			}
		}
	}

	return found, nil
}

// chain returns the ID pid with those of the processes that it descends from.
func chain(pid int, running []lsof.Process) map[int]bool {
	parents := map[int]int{}
	for _, p := range running {
		parents[p.PID] = p.Parent
	}

	found := map[int]bool{}
	for pid > 0 && !found[pid] {
		found[pid] = true
		pid = parents[pid]
	}

	return found
}
