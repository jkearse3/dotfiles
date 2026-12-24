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

	lsof "github.com/jkearse3/dotfiles/packages/go-lsof"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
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
	open, err := openFiles()
	if err != nil {
		return nil, err
	}

	started, err := ps()
	if err != nil {
		return nil, err
	}

	processes := append(started, open...)
	for i := range processes {
		processes[i].path = realpath.Resolve(processes[i].path)
	}

	return processes, nil
}

// openFiles returns the executables, libraries, and working directories of the processes
// that lsof can inspect.
func openFiles() ([]process, error) {
	listed, err := lsof.List("cwd", "txt")
	if err != nil && len(listed) == 0 {
		return nil, err
	}

	roles := map[string]string{
		"cwd": "working directory",
		"txt": "executable",
	}

	var processes []process
	for _, p := range listed {
		for _, file := range p.Files {
			processes = append(processes, process{strconv.Itoa(p.PID), roles[file.Descriptor], file.Path})
		}
	}

	return processes, nil
}

// ps returns the executables of all processes, by the paths they were started with.
// Only macOS's own ps prints these.
func ps() ([]process, error) {
	cmd := exec.Command("/bin/ps", "-axo", "pid=,comm=")
	// In the C locale it prints é as M-CM-).
	cmd.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")

	output, err := cmd.Output()
	if err != nil && len(output) == 0 {
		return nil, fmt.Errorf("ps: %w", err)
	}

	return parsePs(string(output)), nil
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
