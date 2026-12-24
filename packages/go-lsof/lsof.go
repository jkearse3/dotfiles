// Package lsof runs the lsof on PATH and lists the running processes with the files
// they have open.
package lsof

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Process is a running process.
type Process struct {
	PID, Parent int
	// Command is the name of its program.
	Command string
	Files   []File
}

// File is a file that a process has open.
type File struct {
	// Descriptor is what the process has it open as: "cwd" as its working directory,
	// and "txt" as its program or a library.
	Descriptor string
	// Path is its real path.
	Path string
}

// List returns the running processes, each with those files that it has open as one of
// descriptors and that have a path. When lsof fails after it listed some processes, as
// it can when it may not inspect all of them, List returns these and the error.
func List(descriptors ...string) ([]Process, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("lsof", "-w", "+c", "0", "-d", strings.Join(descriptors, ","), "-F", "pRcfn")
	// In another locale it prints some letters as they are, which unescape would not
	// always read back.
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	// Its own working directory is not one that the caller may ask about.
	cmd.Dir = "/"
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	failure := cmd.Run()
	if message := strings.TrimSpace(stderr.String()); failure != nil && message != "" {
		failure = errors.New(message)
	} else if failure != nil {
		failure = fmt.Errorf("lsof: %w", failure)
	}

	processes, err := parse(stdout.String())
	if err != nil {
		return nil, err
	}

	return processes, failure
}

// parse reads the output of lsof, where each line is a field: p starts a process, with
// its parent in R and its command in c, and f a file of it, with its path in n.
func parse(output string) ([]Process, error) {
	var processes []Process
	var process *Process
	var descriptor string
	for line := range strings.Lines(output) {
		value := strings.TrimSuffix(line[1:], "\n")
		if line[0] == 'p' {
			processes = append(processes, Process{})
			process = &processes[len(processes)-1]
		}
		if process == nil {
			return nil, fmt.Errorf("lsof: expected a process, got %q", line)
		}

		var err error
		switch line[0] {
		case 'p':
			process.PID, err = strconv.Atoi(value)
		case 'R':
			process.Parent, err = strconv.Atoi(value)
		case 'c':
			process.Command, err = unescape(value)
		case 'f':
			descriptor = value
		case 'n':
			if !filepath.IsAbs(value) {
				continue // It says why there is no path.
			}

			file := File{Descriptor: descriptor}
			file.Path, err = unescape(value)
			process.Files = append(process.Files, file)
		}
		if err != nil {
			return nil, fmt.Errorf("lsof: cannot read %q: %w", line, err)
		}
	}

	return processes, nil
}

// unescape returns the name that lsof printed as text. In the C locale, lsof writes a
// backslash and all that is not printable ASCII the way Go does. Only for rare control
// characters it prints ^A and the like, which stay so, as a name can have that text.
func unescape(text string) (string, error) {
	return strconv.Unquote(`"` + strings.ReplaceAll(text, `"`, `\"`) + `"`)
}
