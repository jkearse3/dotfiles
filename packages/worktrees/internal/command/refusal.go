package command

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/english"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// refusal returns the error of a command that does not act on w for the reasons, each
// of which says how to clear it. options are those to run the command with again.
func refusal(command string, w worktree.Worktree, reasons []string, options ...string) error {
	again := append([]string{"worktrees", command, w.Label()}, options...)

	return errors.New("refusing to " + command + " " + w.Label() + ":\n- " + strings.Join(reasons, "\n- ") +
		"\nthen run again: " + shell.Command(again...))
}

// stillOpen is the reason that w has the surfaces open.
func stillOpen(w worktree.Worktree, open []surface.Open) string {
	return fmt.Sprintf("it is open in %s; close %s with: %s",
		surface.Count(open), them(len(open)), shell.Command("worktrees", "close", w.Label()))
}

// stillRunning is the reason that processes work in the folder.
func stillRunning(processes []process.Process) string {
	verb := "are"
	if len(processes) == 1 {
		verb = "is"
	}

	pids := make([]string, len(processes))
	for i, p := range processes {
		pids[i] = strconv.Itoa(p.PID)
	}

	return fmt.Sprintf("%s %s running in its folder:\n%s\n  exit %s or cd out of the folder; stop any left with: kill %s",
		english.Count(len(processes), "program"), verb, linesOf(processes), them(len(processes)), strings.Join(pids, " "))
}

// linesOf returns an indented line for each of processes.
func linesOf(processes []process.Process) string {
	lines := make([]string, len(processes))
	for i, p := range processes {
		lines[i] = fmt.Sprintf("    %d  %s  %s", p.PID, p.Command, p.Dir)
	}

	return strings.Join(lines, "\n")
}

// unsavedWork is the reason that the revisions of w, the newest first, would be lost.
// A bookmark at the newest one keeps all of them.
//
// Its commands run jj in the workspace of w, so that they work anywhere, also with a jj
// configuration that keeps other workspaces from changing.
func unsavedWork(w worktree.Worktree, unsaved []worktree.Revision) string {
	lines := make([]string, len(unsaved))
	for i, r := range unsaved {
		summary := r.Summary
		if summary == "" {
			summary = "(no description)"
		}
		if r.IsEmpty {
			summary += " (empty)"
		}
		lines[i] = "    " + r.ChangeID + " " + summary
	}

	jj := shell.Command("jj", "-R", w.Path)

	return fmt.Sprintf("it has work that is not in %s and not under a bookmark:\n%s\n"+
		"  keep it:  %s bookmark create NAME -r %s\n"+
		"  drop it:  %s abandon %s",
		worktree.Trunk, strings.Join(lines, "\n"), jj, unsaved[0].ChangeID, jj, strings.Join(changeIDs(unsaved), " "))
}

// them returns the pronoun for n things.
func them(n int) string {
	if n == 1 {
		return "it"
	}

	return "them"
}
