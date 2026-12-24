package main

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// process is a running process and one of the paths it uses.
type process struct {
	pid string
	// role is what path is to it: its "executable", which a library it loaded counts
	// as too, or its "working directory".
	role string
	path string
}

// listProcesses returns the running processes, each with every path it uses.
func listProcesses() ([]process, error) {
	open, err := lsof()
	if err != nil {
		return nil, err
	}

	started, err := ps()
	if err != nil {
		return nil, err
	}

	processes := append(started, open...)
	for i := range processes {
		processes[i].path = realPath(processes[i].path)
	}

	return processes, nil
}

// lsof returns the executables, libraries, and working directories of the processes
// it can inspect.
func lsof() ([]process, error) {
	// In another locale it prints some letters as they are, which unescape would not
	// always read back.
	output, err := outputOf("C", "lsof", "-d", "cwd,txt", "-Fpfn")
	if err != nil {
		return nil, err
	}

	return parseLsof(output)
}

// parseLsof reads the output of lsof, where each line is a field: p starts a
// process, f a file of it, and n is the path of that file.
func parseLsof(output string) ([]process, error) {
	roles := map[string]string{
		"cwd": "working directory",
		"txt": "executable",
	}

	var processes []process
	var pid, role string
	for line := range strings.Lines(output) {
		value := strings.TrimSuffix(line[1:], "\n")
		switch line[0] {
		case 'p':
			pid = value
		case 'f':
			role = roles[value]
		case 'n':
			if role == "" || !filepath.IsAbs(value) {
				continue
			}

			path, err := unescape(value)
			if err != nil {
				return nil, fmt.Errorf("lsof: cannot read the path %s: %w", value, err)
			}

			processes = append(processes, process{pid, role, path})
		}
	}

	return processes, nil
}

// unescape returns the path that lsof printed as text. In the C locale, lsof writes a
// backslash and all that is not printable ASCII the way Go does. Only for rare control
// characters it prints ^A and the like, which stay so, as a name can have that text.
func unescape(text string) (string, error) {
	return strconv.Unquote(`"` + strings.ReplaceAll(text, `"`, `\"`) + `"`)
}

// ps returns the executables of all processes, by the paths they were started with.
// Only macOS's own ps prints these.
func ps() ([]process, error) {
	// In the C locale it prints é as M-CM-).
	output, err := outputOf("en_US.UTF-8", "/bin/ps", "-axo", "pid=,comm=")
	return parsePs(output), err
}

// parsePs reads the output of ps. It leaves out relative paths, such as
// ./target/debug/app, which lsof lists in full.
func parsePs(output string) []process {
	var processes []process
	for line := range strings.Lines(output) {
		pid, path, _ := strings.Cut(strings.TrimSpace(line), " ")
		path = strings.TrimSpace(path)
		if filepath.IsAbs(path) {
			processes = append(processes, process{pid, "executable", path})
		}
	}

	return processes
}

// outputOf returns what the program name prints in locale. Failing after it printed
// some is fine, as lsof does when it cannot inspect every process.
func outputOf(locale, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL="+locale)

	output, err := cmd.Output()
	if err != nil && len(output) == 0 {
		return "", fmt.Errorf("%s: %w", name, err)
	}

	return string(output), nil
}

// realPath returns path with its links resolved. What is gone keeps its name, and so
// does a link to it.
func realPath(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}

	dir := filepath.Dir(path)
	if dir == path {
		return path
	}

	return filepath.Join(realPath(dir), filepath.Base(path))
}

// fileID tells whether two paths lead to the same file. Their text does not, because
// macOS also finds a file by a name with other capitals or another form of its accents.
type fileID struct {
	device, inode uint64
}

func idOf(info fs.FileInfo) fileID {
	stat := info.Sys().(*syscall.Stat_t)
	return fileID{uint64(stat.Dev), stat.Ino}
}

// filesOnPath returns the file at path, which has no links, and the directories above
// it, from the inside out and without what is gone.
func filesOnPath(path string) []fileID {
	var files []fileID
	for {
		if info, err := os.Stat(path); err == nil {
			files = append(files, idOf(info))
		}

		dir := filepath.Dir(path)
		if dir == path {
			return files
		}

		path = dir
	}
}

// usersOf returns each file that one of processes uses, and each directory with such
// a file in it, with the first process that does.
func usersOf(processes []process) map[fileID]process {
	users := map[fileID]process{}
	seen := map[string]bool{}
	for _, p := range processes {
		if seen[p.path] {
			continue
		}
		seen[p.path] = true

		for _, file := range filesOnPath(p.path) {
			// The directories above it may still be free, as a file can have names in several.
			if _, used := users[file]; !used {
				users[file] = p
			}
		}
	}

	return users
}
