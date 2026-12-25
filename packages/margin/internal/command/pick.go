package command

import (
	"fmt"
	"io"
	"os"
	"strings"

	fzf "github.com/jkearse3/dotfiles/packages/go-fzf"
)

// pickerMargin is the columns that fzf needs beside a line.
const pickerMargin = 4

// pickDocuments has the user mark documents of table, a reply to server.ActionList, in
// fzf, and returns their IDs. fzf draws on screen, the terminal it also reads keys
// from.
func pickDocuments(table string, screen io.Writer) ([]string, error) {
	picked, err := fzf.Pick(screen, table,
		"--multi",
		"--header-lines=1",
		// Tab marks a line and moves down, which would unmark it at the bottom, where
		// fzf starts otherwise.
		"--layout=reverse",
		"--prompt=Close documents (Tab marks several)> ",
	)
	if err != nil {
		return nil, err
	}

	var ids []string
	for line := range strings.Lines(picked) {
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
