package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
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
	output, err := outputOf("lsof", "-d", "cwd,txt", "-Fpfn")
	return parseLsof(output), err
}

// parseLsof reads the output of lsof, where each line is a field: p starts a
// process, f a file of it, and n is the path of that file.
func parseLsof(output string) []process {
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
			if role != "" && filepath.IsAbs(value) {
				processes = append(processes, process{pid, role, value})
			}
		}
	}

	return processes
}

// ps returns the executables of all processes, by the paths they were started with.
// Only macOS's own ps prints these.
func ps() ([]process, error) {
	output, err := outputOf("/bin/ps", "-axo", "pid=,comm=")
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

// outputOf returns what the program name prints. Failing after it printed some is
// fine, as lsof does when it cannot inspect every process.
func outputOf(name string, args ...string) (string, error) {
	output, err := exec.Command(name, args...).Output()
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

// isInside reports whether path is dir or something in it.
func isInside(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}
