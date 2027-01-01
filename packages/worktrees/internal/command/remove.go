package command

import (
	"bufio"
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

func newRemove(env Env) *cobra.Command {
	r := newRun(env, "remove")
	var isClosing bool

	cmd := &cobra.Command{
		Use:   "remove [WORKTREE]",
		Short: "delete a worktree's folder, unless it is in use or has unsaved work",
		Long: `Delete the checkout of a worktree, including ignored files. Its revisions stay in the
repository. remove refuses while the worktree is open in Rex, programs run in its
folder, or it has unsaved work.

It asks for confirmation with --close, and for the current worktree unless that is
named.

` + currentHelp,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: env.completeWorktree,
		RunE: r.start(func(args []string) error {
			w, ok, err := r.previewableTarget(args)
			if !ok || err != nil {
				return err
			}

			return r.remove(w, isClosing, len(args) > 0)
		}),
	}
	cmd.Flags().BoolVarP(&isClosing, "close", "c", false,
		"confirm and close all its Rex sessions before removal; remaining programs or unsaved work still block deletion")
	r.addPreviewFlags(cmd, "show the plan and check for blockers without closing or deleting anything")

	return cmd
}

// remove deletes the folder of w, and with isClosing first closes its surfaces. It asks
// the user before that, and also when they are in the folder and did not name it.
func (r *run) remove(w worktree.Worktree, isClosing, isNamed bool) error {
	isInside := worktree.Contains(realpath.Resolve(w.Path), r.dir)
	open, err := surface.OpenIn(w, r.Apps)
	if err != nil {
		return err
	}

	var closing []surface.Open
	if isClosing {
		closing = open
	}

	plan := removal{
		Worktree: w,
		Surfaces: surface.Keys(closing),
	}
	needsConsent := r.IsUnattended() || isClosing || isInside && !isNamed
	if plan.Checkout, err = r.checkoutID(w); err != nil {
		return err
	}
	if r.IsUnattended() {
		r.Result.Close = &isClosing
		r.Result.SessionsToClose = sessionIDs(closing)
		if err := r.CheckPlan(plan.Checkout, closing); err != nil {
			return err
		}
		r.Result.DeletesIgnoredFiles = true
	}

	if err := r.previewRemoval(w, open, isClosing); err != nil || r.Result.DryRun {
		return err
	}

	if needsConsent && !r.IsUnattended() && !r.confirm() {
		return errors.New("removal cancelled")
	}
	if err := r.finish(plan, needsConsent); err != nil {
		return err
	}

	r.Result.Effects.Removed = true
	if isInside {
		r.note("This shell's directory was inside %s, which is gone; cd elsewhere", w.Path)
	}

	return nil
}

// previewRemoval says what remove will do, or fails if it cannot. A surface that is to
// be closed is no blocker, nor are programs then, as these may be the ones in it.
func (r *run) previewRemoval(w worktree.Worktree, open []surface.Open, isClosing bool) error {
	if err := worktree.CheckRemoval(w, r.repositories); err != nil {
		return err
	}
	running, err := r.processesIn(w)
	if err != nil {
		return err
	}

	if isClosing && len(open) > 0 {
		if len(running) > 0 {
			r.say("Programs still running after close will prevent removal:\n%s", linesOf(running))
		}
		if err := r.checkRemovable(w, nil, nil, "--close"); err != nil {
			return err
		}
		if err := r.describe(open); err != nil {
			return err
		}
	} else {
		var options []string
		if isClosing {
			options = []string{"--close"}
		}
		if err := r.checkRemovable(w, open, running, options...); err != nil {
			return err
		}
	}

	r.say("Remove %s: delete its folder %s (including ignored files); its revisions stay in the repository", w.Label(), w.Path)
	if r.Result.DryRun {
		r.say("Dry run; nothing changed.")
	}

	return r.printErr
}

// processesIn returns the programs that work in the folder of w.
func (r *run) processesIn(w worktree.Worktree) ([]process.Process, error) {
	found, err := process.In([]string{w.Path})
	if err != nil {
		return nil, err
	}

	r.Result.Processes = append([]process.Process{}, found[w.Path]...)

	return found[w.Path], nil
}

// checkRemovable fails when w has unsaved work, or when there are surfaces or processes.
// options are those to run remove with again.
func (r *run) checkRemovable(w worktree.Worktree, open []surface.Open, running []process.Process, options ...string) error {
	var reasons []string
	if len(open) > 0 {
		r.Block(operation.OpenSessions)
		r.Result.Open = idsOf(open)
		reasons = append(reasons, stillOpen(w, open))
	}
	if len(running) > 0 {
		r.Block(operation.RunningProcesses)
		reasons = append(reasons, stillRunning(running))
	}

	status, err := worktree.ReadStatus(w)
	if err != nil {
		return err
	}
	if len(status.Unsaved) > 0 {
		r.Block(operation.UnsavedWork)
		r.Result.Unsaved = changeIDs(status.Unsaved)
		reasons = append(reasons, unsavedWork(w, status.Unsaved))
	}
	if len(reasons) > 0 {
		return refusal("remove", w, reasons, options...)
	}

	return nil
}

// confirm asks the user whether to go on.
func (r *run) confirm() bool {
	r.cmd.PrintErr("Proceed? [y/N] ")
	answer, _ := bufio.NewReader(r.cmd.InOrStdin()).ReadString('\n') // At its end it is no.
	answer = strings.ToLower(strings.TrimSpace(answer))

	return answer == "y" || answer == "yes"
}

// removal is a plan that was confirmed.
type removal struct {
	Worktree worktree.Worktree
	// Checkout is worktree.CheckoutID of it.
	Checkout string
	// Surfaces are surface.Keys of those to close.
	Surfaces []string
}

// finish carries out the plan. One that closes surfaces may close the terminal of this
// program too, even if the app does not say so, and another process has to do it.
func (r *run) finish(plan removal, isConfirmed bool) error {
	if !isConfirmed {
		return r.deleteCheckout(plan)
	}
	if len(plan.Surfaces) == 0 {
		return r.finishRemoval(plan)
	}

	text, err := json.Marshal(plan)
	if err != nil {
		return err
	}

	output, err := r.Detach(finishCommand, string(text))
	r.cmd.PrintErr(output.Stderr)

	// Its report counts even if it was ended right after that.
	var result operation.Result
	reportErr := json.Unmarshal([]byte(output.Stdout), &result)
	if reportErr == nil {
		return r.Adopt(result)
	}

	r.Result.Partial = true

	return fmt.Errorf("removing %s stopped, and its sessions may be closed: %w", plan.Worktree.Label(), cmp.Or(err, reportErr))
}

const finishCommand = "finish-removal"

// newFinishRemoval returns the command that finish starts. It prints its result even if
// that is a failure, and shows a failure to the user itself when nobody else can.
func newFinishRemoval(env Env) *cobra.Command {
	r := newRun(env, "remove")
	r.JSON = true

	return &cobra.Command{
		Use:    finishCommand + " PLAN",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var plan removal
			if err := json.Unmarshal([]byte(args[0]), &plan); err != nil {
				return err
			}

			err := r.start(func([]string) error { return r.finishRemoval(plan) })(cmd, nil)
			if err != nil && r.IsOrphan() {
				label := plan.Worktree.Label()
				r.Notify("Could not remove " + label + ". Check " + shell.Command("worktrees", "remove", "--dry-run", label))
			}

			return nil
		},
	}
}

// finishRemoval closes the surfaces of the plan and deletes the folder, unless something
// is not as the plan has it, or would be lost.
func (r *run) finishRemoval(plan removal) error {
	w := plan.Worktree
	open, err := surface.OpenIn(w, r.Apps)
	if err != nil {
		return err
	}

	if err := r.checkCheckout(plan); err != nil {
		return err
	}
	if !slices.Equal(surface.Keys(open), plan.Surfaces) {
		return operation.Errorf(operation.StaleConfirmation, "%s or its sessions changed; retry removal", w.Label())
	}

	if len(open) > 0 {
		if err := worktree.CheckRemoval(w, r.repositories); err != nil {
			return err
		}
		if err := r.checkRemovable(w, nil, nil, "--close"); err != nil {
			return err
		}
		if err := r.closeAll(w, open); err != nil {
			return err
		}
	}

	running, err := r.processesIn(w)
	// Rex can say that it closed a session before the shells in it have ended.
	for deadline := time.Now().Add(2 * time.Second); err == nil && len(running) > 0 && len(open) > 0 && time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		running, err = r.processesIn(w)
	}
	if err != nil {
		return err
	}

	if open, err = surface.OpenIn(w, r.Apps); err != nil {
		return err
	}
	if err := r.checkRemovable(w, open, running); err != nil {
		return err
	}
	return r.deleteCheckout(plan)
}

func (r *run) deleteCheckout(plan removal) error {
	if err := r.checkCheckout(plan); err != nil {
		return err
	}
	return worktree.Delete(plan.Worktree, r.repositories, r.cmd.ErrOrStderr())
}

// checkCheckout fails when the worktree is no longer in the folder that the plan has.
func (r *run) checkCheckout(plan removal) error {
	checkout, err := r.checkoutID(plan.Worktree)
	if err != nil {
		return err
	}
	if checkout != plan.Checkout {
		return operation.Errorf(operation.StaleConfirmation, "%s changed; retry removal", plan.Worktree.Label())
	}

	return nil
}
