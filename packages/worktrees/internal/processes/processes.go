// Package processes finds the programs in a worktree's folder, which remove
// must not delete from under them.
//
// A program counts when its working directory is the folder or inside it,
// whichever terminal app, or none, started it, so the check covers apps that
// have no driver. Programs with only a file open inside the folder are not
// found; shells and editors sit in the project they work on.
package processes

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"worktrees/internal/command"
	"worktrees/internal/worktree"
)

// Process is a running program: its process ID, command name, and working
// directory.
type Process struct {
	PID     int
	Command string
	Cwd     string
}

// WorkingIn returns every process whose working directory is FOLDER or inside
// it, sorted by process ID. This process and the processes that started it,
// such as the shell that ran the command, are left out, so a command run
// from inside FOLDER does not count itself. It fails when lsof,
// $WORKTREES_LSOF_PATH else lsof on PATH, cannot list the processes.
func WorkingIn(folder string) ([]Process, error) {
	processes, parents, err := listProcesses()
	if err != nil {
		return nil, err
	}

	callers := ancestors(os.Getpid(), parents)
	resolved := worktree.RealPath(folder)
	var found []Process
	for _, process := range processes {
		if !callers[process.PID] && worktree.IsInside(process.Cwd, resolved) {
			found = append(found, process)
		}
	}
	slices.SortStableFunc(found, func(a, b Process) int { return a.PID - b.PID })
	return found, nil
}

// listProcesses returns every process lsof can see with its working
// directory, and each process's parent ID.
func listProcesses() ([]Process, map[int]int, error) {
	lsof := os.Getenv("WORKTREES_LSOF_PATH")
	if lsof == "" {
		lsof = "lsof"
	}
	// +c 0 keeps whole command names; -w, -n, and -P skip warnings and name
	// lookups. lsof runs from / so its own working directory is never inside
	// the folder.
	result, err := command.Run(command.Spec{
		Name: lsof,
		Args: []string{"-w", "-n", "-P", "+c", "0", "-d", "cwd", "-F", "pcRn"},
		Dir:  "/",
	})
	if err != nil {
		return nil, nil, fmt.Errorf("could not list running programs with lsof: %w", err)
	}
	if result.ExitCode != 0 {
		detail := strings.TrimSpace(result.Stderr)
		if detail == "" {
			detail = fmt.Sprintf("it exited with %d", result.ExitCode)
		}
		return nil, nil, fmt.Errorf("could not list running programs with lsof: %s", detail)
	}
	return parseLsofFields(result.Stdout)
}

// parseLsofFields parses lsof's -F pcRn output: per process, p gives its ID,
// R its parent's, c its command, and n its working directory.
func parseLsofFields(output string) ([]Process, map[int]int, error) {
	var processes []Process
	parents := map[int]int{}
	pid := -1
	name := ""
	for line := range strings.Lines(output) {
		line = strings.TrimSuffix(line, "\n")
		if line == "" {
			continue
		}
		field, value := line[0], line[1:]
		switch field {
		case 'p', 'R':
			number, err := strconv.Atoi(value)
			if err != nil {
				return nil, nil, fmt.Errorf("could not list running programs with lsof: unexpected field %q", line)
			}
			if field == 'p' {
				pid = number
				name = ""
			} else {
				parents[pid] = number
			}
		case 'c':
			name = value
		case 'n':
			processes = append(processes, Process{
				PID:     pid,
				Command: name,
				Cwd:     value,
			})
		}
	}
	return processes, parents, nil
}

// ancestors returns PID and every process above it in PARENTS, the chain
// that started it.
func ancestors(pid int, parents map[int]int) map[int]bool {
	chain := map[int]bool{}
	for !chain[pid] && pid > 0 {
		chain[pid] = true
		pid = parents[pid]
	}
	return chain
}
