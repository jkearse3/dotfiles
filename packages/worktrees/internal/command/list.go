package command

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/listing"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newList(env Env) *cobra.Command {
	r := newRun(env, "list")
	var isCurrent, asJSON, asNames bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "list all worktrees with their state, where they are open, and their task",
		Long: `List the worktrees of every registered repository with their state, where they are
open, and their task.

With --json, "open" has an {"app", "id"} object for each Rex session of a worktree.
Check open_errors and process_error before you take a worktree for inactive.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := r.start(func([]string) error { return r.list(isCurrent, asJSON, asNames) })(cmd, args)
			if err == nil || !isCurrent || !asJSON {
				return err
			}

			return errors.Join(err, printJSON(cmd.OutOrStdout(), map[string]string{
				"error":   "inventory_failed",
				"message": err.Error(),
			}, json.Deterministic(true)))
		},
	}
	cmd.Flags().BoolVar(&isCurrent, "current", false, "only the registered repository of the current directory")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print a JSON array instead of a table")
	cmd.Flags().BoolVar(&asNames, "names", false,
		"print only what open, rename, reset, close, and remove accept as WORKTREE, one per line, without reading the state")
	cmd.MarkFlagsMutuallyExclusive("json", "names")

	return cmd
}

// list prints the worktrees, with isCurrent only those of the current repository, which
// it then has to be able to read.
func (r *run) list(isCurrent, asJSON, asNames bool) error {
	if isCurrent {
		repository, err := worktree.CurrentRepository(r.dir, r.repositories)
		if err != nil {
			return err
		}

		r.repositories = []worktree.Repository{repository}
	}

	if asNames {
		for _, reference := range references(r.listWorktrees(), r.dir, r.repositories) {
			r.say("%s", reference)
		}
		return nil
	}

	worktrees, unreadable := worktree.ListAll(r.repositories)
	if isCurrent && len(unreadable) > 0 {
		return skipped(unreadable[0])
	}
	r.warnOf(unreadable)

	open, failures := r.openByLabel(worktrees)
	rows := listing.Rows(worktrees, open)
	r.noteIfUnregistered()

	if asJSON {
		return printJSON(r.cmd.OutOrStdout(), recordsOf(rows, failures), jsontext.WithIndent("  "), json.FormatNilSliceAsNull(true))
	}

	if len(rows) == 0 {
		r.note("No worktrees; create one with: worktrees new NAME")
		return nil
	}

	header, lines := listing.Table(rows)
	r.say("%s", header)
	for _, line := range lines {
		r.say("%s", line)
	}

	return nil
}

// record is what --json prints about a worktree. It has null for what is not known.
type record struct {
	Label        string            `json:"label"`
	Path         string            `json:"path"`
	State        string            `json:"state"`
	Task         string            `json:"task"`
	Error        *string           `json:"error"`
	Unsaved      []string          `json:"unsaved"`
	Processes    []process.Process `json:"processes"`
	ProcessError *string           `json:"process_error"`
	// OpenErrors has the errors of the apps that could not be asked, by their IDs. What
	// they show is missing from Open.
	OpenErrors map[string]string `json:"open_errors"`
	Open       []openRecord      `json:"open"`
}

type openRecord struct {
	App string `json:"app"`
	ID  string `json:"id"`
}

func recordsOf(rows []listing.Row, failures []surface.AppError) []record {
	folders := make([]string, len(rows))
	for i, row := range rows {
		folders[i] = row.Worktree.Path
	}
	processes, processErr := process.In(folders)

	openErrors := map[string]string{}
	for _, failure := range failures {
		openErrors[failure.App.ID] = failure.Err.Error()
	}

	records := make([]record, len(rows))
	for i, row := range rows {
		records[i] = record{
			Label:        row.Worktree.Label(),
			Path:         row.Worktree.Path,
			State:        row.State(),
			Task:         row.Status.Task,
			Error:        textOf(row.Err),
			ProcessError: textOf(processErr),
			OpenErrors:   openErrors,
			Open:         []openRecord{},
		}
		if row.Err == nil {
			records[i].Unsaved = changeIDs(row.Status.Unsaved)
		}
		if processErr == nil {
			records[i].Processes = append([]process.Process{}, processes[row.Worktree.Path]...)
		}
		for _, open := range row.Open {
			records[i].Open = append(records[i].Open, openRecord{open.App.ID, open.ID})
		}
	}

	return records
}

func textOf(err error) *string {
	if err == nil {
		return nil
	}

	return new(err.Error())
}

func changeIDs(revisions []worktree.Revision) []string {
	ids := make([]string, len(revisions))
	for i, r := range revisions {
		ids[i] = r.ChangeID
	}

	return ids
}
