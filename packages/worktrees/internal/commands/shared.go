// Package commands implements what each worktrees command does once its
// command line is parsed: new, open, rename, list, reset, close, remove, and
// the repo commands.
package commands

import (
	"errors"
	"fmt"
	"strings"

	"worktrees/internal/messages"
	"worktrees/internal/processes"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// checkLabelFits fails when label REPOSITORYNAME/NAME is longer than one of
// DRIVERS' apps accepts, saying how many UTF-8 bytes NAME may have. new and
// rename run it before changing anything.
func checkLabelFits(repositoryName, name string, drivers []surface.Driver) error {
	breach, found := surface.FindLabelLimitBreach(repositoryName+"/"+name, drivers)
	if !found {
		return nil
	}
	return errors.New(labelLimitMessage(breach, repositoryName, ""))
}

// labelLimitMessage says that BREACH's label is too long, and how many UTF-8
// bytes the name of a worktree of repository REPOSITORYNAME may have.
// RENAMING is the label of the existing worktree to suggest renaming, or ""
// for a name not yet given to one. When REPOSITORYNAME alone fills the
// limit, no name fits, and the message says so instead.
func labelLimitMessage(breach surface.LabelLimitBreach, repositoryName, renaming string) string {
	room := breach.MaxLabelBytes - len(repositoryName+"/")
	if room < 1 {
		return fmt.Sprintf("%s, and %s/ alone leaves no room for a name", breach, repositoryName)
	}
	if renaming == "" {
		return fmt.Sprintf("%s, so give a name of at most %d bytes", breach, room)
	}
	return fmt.Sprintf("%s, so give it a name of at most %d bytes with: worktrees rename %s NEW", breach, room, renaming)
}

// refusal is the error for COMMAND refusing WORKTREE for BLOCKERS, each a
// reason with how to clear it.
func refusal(command string, refused worktree.Worktree, blockers []string) error {
	var reasons []string
	for _, blocker := range blockers {
		reasons = append(reasons, "- "+blocker)
	}
	return fmt.Errorf(
		"refusing to %s %s:\n%s\nthen run again: worktrees %s %s",
		command, refused.Label, strings.Join(reasons, "\n"), command, refused.Label,
	)
}

// processesBlocker describes the PROCESSES running in a worktree's folder,
// with how to end them.
func processesBlocker(running []processes.Process) string {
	var listing, pids []string
	for _, process := range running {
		listing = append(listing, fmt.Sprintf("    %d  %s  %s", process.PID, process.Command, process.Cwd))
		pids = append(pids, fmt.Sprint(process.PID))
	}
	verb, them := "are", "them"
	if len(running) == 1 {
		verb, them = "is", "it"
	}
	return fmt.Sprintf(
		"%s %s running in its folder:\n%s\n  exit %s or cd out of the folder; stop any left with: kill %s",
		messages.CountedNoun(len(running), "program"), verb, strings.Join(listing, "\n"), them, strings.Join(pids, " "),
	)
}

// unsavedWorkBlocker describes WORKTREE's UNSAVED revisions, newest first,
// with the jj commands that keep or drop them. A bookmark on the newest
// revision keeps every unsaved revision, since each one beneath it is then
// under a bookmark too. The commands run jj in WORKTREE's own workspace, so
// they work from any directory, and so a jj configuration that makes other
// workspaces' working copies immutable does not refuse abandoning the
// worktree's.
func unsavedWorkBlocker(blocked worktree.Worktree, unsaved []worktree.Revision) string {
	var revisions, changeIDs []string
	for _, revision := range unsaved {
		summary := revision.Summary
		if summary == "" {
			summary = "(no description)"
		}
		line := fmt.Sprintf("    %s %s", revision.ChangeID, summary)
		if revision.IsEmpty {
			line += " (empty)"
		}
		revisions = append(revisions, line)
		changeIDs = append(changeIDs, revision.ChangeID)
	}
	jj := "jj -R " + messages.ShellQuote(blocked.Path)
	return fmt.Sprintf(
		"it has work that is not in %s and not under a bookmark:\n%s\n  keep it:  %s bookmark create NAME -r %s\n  drop it:  %s abandon %s",
		worktree.Trunk, strings.Join(revisions, "\n"), jj, unsaved[0].ChangeID, jj, strings.Join(changeIDs, " "),
	)
}

// checkSurfaceIDs fails when one of SURFACES, as DRIVER's app listed them,
// has no ID to relabel it by.
func checkSurfaceIDs(driver surface.Driver, surfaces []surface.Surface) error {
	for _, listed := range surfaces {
		if listed.ID == "" {
			return fmt.Errorf("%s listed a %s %s without an ID", driver.AppName(), driver.SurfaceNoun(), listed.Label)
		}
	}
	return nil
}

// relabel is a surface to give the label Label in place.
type relabel struct {
	open  surface.Open
	label string
}

// relabelFailure is a relabel that failed, and why.
type relabelFailure struct {
	relabel relabel
	err     error
}

// relabelSurfaces gives each surface in RELABELS its new label in place and
// returns those relabelled and those that failed. A failure does not stop
// the others.
func relabelSurfaces(relabels []relabel) ([]relabel, []relabelFailure) {
	var done []relabel
	var failures []relabelFailure
	for _, wanted := range relabels {
		if err := wanted.open.Driver.Rename(wanted.open.Surface, wanted.label); err != nil {
			failures = append(failures, relabelFailure{
				relabel: wanted,
				err:     err,
			})
			continue
		}
		done = append(done, wanted)
	}
	return done, failures
}

// handRelabelLines lists each of FAILURES with why it failed and the command
// that relabels it by hand.
func handRelabelLines(failures []relabelFailure) string {
	var lines []string
	for _, failure := range failures {
		open := failure.relabel.open
		lines = append(lines, fmt.Sprintf(
			"- %s %s %s: %s\n  rename it with: %s",
			open.Driver.AppName(), open.Driver.SurfaceNoun(), open.Surface.ID, failure.err,
			open.Driver.RenameCommand(open.Surface, failure.relabel.label),
		))
	}
	return strings.Join(lines, "\n")
}

// failedOpens returns the surfaces of FAILURES.
func failedOpens(failures []relabelFailure) []surface.Open {
	var opens []surface.Open
	for _, failure := range failures {
		opens = append(opens, failure.relabel.open)
	}
	return opens
}

// itOrThem returns "it" for one and "them" for several.
func itOrThem(count int) string {
	if count == 1 {
		return "it"
	}
	return "them"
}
