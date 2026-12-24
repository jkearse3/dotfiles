// Command scratch-sweep reports and removes build output that was left in
// temporary directories and can be made again, such as a Cargo target directory.
//
// It removes one only when nothing in it was written for as long as asked, nobody
// holds its build locks, and no process runs in it or from it.
package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
)

func main() {
	cli.Main(newCommand(temporaryRoots, listProcesses))
}

// newCommand returns the program, which scans defaultRoots when it is given no ROOT.
func newCommand(defaultRoots func() []string, listProcesses func() ([]process, error)) *cobra.Command {
	s := sweep{
		findUsers: func() (map[fileID]process, error) {
			processes, err := listProcesses()
			return usersOf(processes), err
		},
	}

	root := &cobra.Command{
		Use: "scratch-sweep",
		Long: "Report and remove idle build output, such as Cargo target directories, left in\n" +
			"temporary directories. Other files are never touched.\n\n" +
			"Without ROOT, it scans /tmp/agent-$UID, /tmp/claude-$UID, and the temporary\n" +
			"directory that macOS gives the user.\n\n" +
			"Exit status: 0 on success, also when it skips directories, 1 when one could not\n" +
			"be removed completely, and 2 for a command line it does not accept.",
	}
	root.AddCommand(
		newSweepCommand("report", "list build directories and what clean would do; delete nothing", defaultRoots, s, report),
		newSweepCommand("clean", "remove build directories that are idle and not in use", defaultRoots, s, clean),
	)

	return root
}

// newSweepCommand returns a command that calls run with the build directories it
// finds and s, to which its options add.
func newSweepCommand(
	name, short string,
	defaultRoots func() []string,
	s sweep,
	run func(io.Writer, []buildDir, sweep) error,
) *cobra.Command {
	var selected []kind
	names := strings.Join(kindNames(), ", ")

	cmd := &cobra.Command{
		Use:                   name + " [--idle-for DURATION] [--kind KIND]... [ROOT]...",
		Short:                 short,
		DisableFlagsInUseLine: true,
		Args:                  checkRoots,
		ValidArgsFunction:     cobra.FixedCompletions(nil, cobra.ShellCompDirectiveFilterDirs),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				args = defaultRoots()
			}
			if len(selected) == 0 {
				selected = kinds
			}

			for i, dir := range args {
				if filepath.IsAbs(dir) {
					continue
				}

				cwd, err := currentDir()
				if err != nil {
					return err
				}

				// filepath.Join would drop a link together with the .. after it, which
				// leads out of the link's target instead.
				args[i] = cwd + "/" + dir
			}

			roots, err := scanRoots(args)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			dirs, unreadable := findBuildDirs(roots, selected)
			for _, err := range unreadable {
				if _, err := fmt.Fprintf(out, "note: %v\n", err); err != nil {
					return err
				}
			}

			if len(dirs) == 0 {
				_, err := fmt.Fprintf(out, "No build directories found under: %s\n",
					cmp.Or(strings.Join(roots, ", "), "(no existing roots)"))

				return err
			}

			return run(out, dirs, s)
		},
	}

	flags := cmd.Flags()
	flags.Func("idle-for", "skip build directories with anything in them written within `DURATION`:\n"+
		"0, or a whole number followed by s, m, h, or d (default 0)", func(text string) (err error) {
		s.idleFor, err = parseDuration(text)
		return err
	})
	flags.Func("kind", "look only for this `KIND` of build output; give it again to add another\n"+
		"(default all: "+names+")", func(name string) error {
		i := slices.Index(kindNames(), name)
		if i < 0 {
			return errors.New("must be one of " + names)
		}

		selected = append(selected, kinds[i])

		return nil
	})
	// This fails only for an option the command does not have.
	_ = cmd.RegisterFlagCompletionFunc("kind", cobra.FixedCompletions(kindNames(), cobra.ShellCompDirectiveNoFileComp))

	return cmd
}

func kindNames() []string {
	var names []string
	for _, k := range kinds {
		names = append(names, k.name)
	}

	return names
}

func checkRoots(_ *cobra.Command, roots []string) error {
	for _, root := range roots {
		if !isDir(root) {
			return fmt.Errorf("root is not a directory: %s", root)
		}
	}

	return nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// currentDir returns the path of the current directory, as a process in it is listed.
// It fails when the directory is gone.
func currentDir() (string, error) {
	// os.Getwd returns the shell's path, which may have other capitals.
	path, err := syscall.Getwd()
	if err != nil {
		return "", err
	}

	// On macOS that is also the path of a directory that is gone, and another one may
	// be there now.
	here, err := os.Stat(".")
	if err != nil {
		return "", err
	}

	there, err := os.Stat(path)
	if err != nil {
		return "", err
	}

	if !os.SameFile(here, there) {
		return "", fmt.Errorf("the current directory is no longer at %s", path)
	}

	return path, nil
}

// temporaryRoots returns the directories where agents put copies to build, whether
// or not they exist: those of the agent launchers, Claude's own, and the user's.
func temporaryRoots() []string {
	uid := os.Getuid()
	roots := []string{fmt.Sprintf("/tmp/agent-%d", uid), fmt.Sprintf("/tmp/claude-%d", uid)}

	// An agent's TMPDIR is in the first of them, so macOS has to name the user's.
	output, err := exec.Command("/usr/bin/getconf", "DARWIN_USER_TEMP_DIR").Output()
	if temp := strings.TrimSpace(string(output)); err == nil && filepath.IsAbs(temp) {
		roots = append(roots, temp)
	}

	return roots
}

// scanRoots returns the real paths of those of dirs that exist, sorted and without
// any inside another.
func scanRoots(dirs []string) ([]string, error) {
	found := map[fileID]string{}
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}

		path, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return nil, err
		}

		found[idOf(info)] = path
	}

	var roots []string
	for id, path := range found {
		nested := slices.ContainsFunc(filesOnPath(path), func(dir fileID) bool {
			return dir != id && found[dir] != ""
		})
		if !nested {
			roots = append(roots, path)
		}
	}

	slices.Sort(roots)

	return roots, nil
}

// report prints what clean would do with each of dirs.
func report(out io.Writer, dirs []buildDir, s sweep) error {
	// One list of processes serves the whole report. No build has to wait for it, as
	// no lock is held yet.
	users, err := s.findUsers()
	s.findUsers = func() (map[fileID]process, error) { return users, err }

	var total, removable int64
	var count int
	for _, dir := range dirs {
		var line string
		release, err := s.claim(&dir)
		if err != nil {
			line = fmt.Sprintf("skip %s: %v", dir, err)
		} else {
			release()
			count++
			removable += dir.bytes
			line = "would remove " + dir.String()
		}

		total += dir.bytes

		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}

	_, err = fmt.Fprintf(out, "\n%s, %s; clean would remove %d (%s)\n",
		countBuildDirs(len(dirs)), formatBytes(total), count, formatBytes(removable))

	return err
}

// clean removes those of dirs that are idle and not in use, and prints what became
// of each. It fails when a part of one is left.
func clean(out io.Writer, dirs []buildDir, s sweep) error {
	var freed int64
	var removed, skipped int
	var failures []error
	for _, dir := range dirs {
		var line string
		hidden, err := s.setAside(&dir)
		if err != nil {
			skipped++
			line = fmt.Sprintf("skip %s: %v", dir, err)
		} else if err := os.RemoveAll(hidden); err != nil {
			failures = append(failures, fmt.Errorf("could not remove %s: %w; the rest is in %s", dir, err, hidden))
			continue
		} else {
			removed++
			freed += dir.bytes
			line = "removed " + dir.String()
		}

		if _, err := fmt.Fprintln(out, line); err != nil {
			return errors.Join(append(failures, err)...)
		}
	}

	_, err := fmt.Fprintf(out, "\nFreed %s from %s; %d skipped, %d failed\n",
		formatBytes(freed), countBuildDirs(removed), skipped, len(failures))

	return errors.Join(append(failures, err)...)
}

func countBuildDirs(n int) string {
	if n == 1 {
		return "1 build directory"
	}

	return fmt.Sprintf("%d build directories", n)
}
