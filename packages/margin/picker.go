package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// pickerMargin is the columns that fzf needs beside a line.
const pickerMargin = 4

// The statuses fzf exits with when the user picks nothing: no line matches what was
// typed, or Esc or ctrl-c.
const (
	fzfNoMatch     = 1
	fzfInterrupted = 130
)

// pickDocuments has the user mark documents of table, which listTable made, in fzf,
// and returns their IDs. fzf draws on screen, the terminal it also reads keys from.
func pickDocuments(table string, screen io.Writer) ([]string, error) {
	fzf := exec.Command("fzf",
		"--multi",
		"--header-lines=1",
		// Tab marks a line and moves down, which would unmark it at the bottom, where
		// fzf starts otherwise.
		"--layout=reverse",
		"--prompt=Close documents (Tab marks several)> ",
	)
	fzf.Stdin = strings.NewReader(table)
	fzf.Stderr = screen

	output, err := fzf.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if exit.ExitCode() == fzfNoMatch || exit.ExitCode() == fzfInterrupted {
			return nil, nil
		}

		return nil, fmt.Errorf("fzf failed: %w", err)
	}
	if err != nil {
		return nil, fmt.Errorf("fzf could not run: %w", err)
	}

	var ids []string
	for line := range strings.Lines(string(output)) {
		id, _, _ := strings.Cut(line, " ")
		ids = append(ids, id)
	}

	return ids, nil
}

// checkTerminal fails when no terminal belongs to the process, where fzf would wait
// for keys that nobody can type.
func checkTerminal() error {
	terminal, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("there is no terminal to pick one in: %w", err)
	}

	return terminal.Close()
}
