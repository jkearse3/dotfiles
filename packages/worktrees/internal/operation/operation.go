// Package operation is what a command that changes a worktree has for scripts: the
// result it prints as JSON, and the token that confirms a preview of it.
package operation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// Operation is a run of a command that changes a worktree.
type Operation struct {
	// JSON tells whether the result is printed as JSON.
	JSON bool
	// Token confirms the plan that the preview with this token had. It is nil without
	// one, and gives no other permission.
	Token *string
	// Result is what is known and done so far.
	Result Result
}

// Result is what scripts read. What does not apply, or is not known, is left out.
type Result struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`
	DryRun  bool   `json:"dry_run"`
	// Worktree and Path are the label and the folder that the worktree has now.
	Worktree string `json:"worktree,omitzero"`
	Path     string `json:"path,omitzero"`

	// These are the plan, which Confirmation is the token for in a preview.
	Apps                []string `json:"apps,omitzero"`
	SessionsToClose     []string `json:"sessions_to_close,omitzero"`
	Close               *bool    `json:"close,omitzero"`
	Current             string   `json:"current,omitzero"`
	Destination         string   `json:"destination,omitzero"`
	DeletesIgnoredFiles bool     `json:"deletes_ignored_files,omitzero"`
	Confirmation        string   `json:"confirmation,omitzero"`
	CanProceed          *bool    `json:"can_proceed,omitzero"`

	// Blockers are why the command refuses, and the next three are what these are about.
	Blockers  []Blocker         `json:"blockers"`
	Open      []string          `json:"open,omitzero"`
	Processes []process.Process `json:"processes,omitzero"`
	Unsaved   []string          `json:"unsaved,omitzero"`

	// Effects are what the command did, even if it failed later. Partial tells that it
	// failed after it did something, or without Effects, that it may have.
	Effects Effects `json:"effects"`
	Partial bool    `json:"partial"`
	// WorkspacePresent tells that the worktree is there though creating it failed.
	WorkspacePresent bool      `json:"workspace_present,omitzero"`
	Sessions         []Session `json:"sessions,omitzero"`
	// Adopted are the sessions that had the new name already, and FailedSessions those
	// that kept the old one.
	Adopted        []string `json:"adopted,omitzero"`
	FailedSessions []string `json:"failed_sessions,omitzero"`

	Error   Code   `json:"error,omitzero"`
	Message string `json:"message,omitzero"`
}

// Effects are changes that a command made. Sessions are named by their IDs.
type Effects struct {
	// Registered is the name that the repository was registered under.
	Registered      string   `json:"registered,omitzero"`
	Created         bool     `json:"created,omitzero"`
	CreatedSessions []string `json:"created_sessions,omitzero"`
	Focused         []string `json:"focused,omitzero"`
	// RenamedFrom is the label that the worktree had before.
	RenamedFrom string   `json:"renamed_from,omitzero"`
	Relabeled   []string `json:"relabeled,omitzero"`
	Reset       bool     `json:"reset,omitzero"`
	Closed      []string `json:"closed,omitzero"`
	Removed     bool     `json:"removed,omitzero"`
}

// Session is a session that a worktree was opened in.
type Session struct {
	App       string `json:"app"`
	ID        string `json:"id"`
	IsCreated bool   `json:"created"`
	// IsFocused tells whether an app shows it, or is nil when asking for that failed.
	IsFocused *bool `json:"focused"`
}

// Blocker is why a command refuses to act on a worktree.
type Blocker string

// The blockers.
const (
	OpenSessions     Blocker = "open_sessions"
	RunningProcesses Blocker = "running_processes"
	UnsavedWork      Blocker = "unsaved_work"
)

// Code tells scripts why a command failed.
type Code string

// The codes.
const (
	TargetRequired       Code = "target_required"
	InvalidRequest       Code = "invalid_request"
	ConfirmationRequired Code = "confirmation_required"
	StaleConfirmation    Code = "stale_confirmation"
	Blocked              Code = "blocked"
	SessionError         Code = "session_error"
	OperationFailed      Code = "operation_failed"
)

// Error is an error with the code for it.
type Error struct {
	Code    Code
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errorf returns an Error with the message that fmt.Sprintf makes.
func Errorf(code Code, format string, args ...any) error {
	return &Error{code, fmt.Sprintf(format, args...)}
}

// IsUnattended tells whether a script runs the command, which then neither asks nor
// chooses anything.
func (o *Operation) IsUnattended() bool {
	return o.JSON || o.Token != nil
}

// SetTarget records the worktree that the command acts on.
func (o *Operation) SetTarget(w worktree.Worktree) {
	o.Result.Worktree = w.Label()
	o.Result.Path = w.Path
}

// CheckPlan makes the token for the plan, or in a run that is no preview, fails unless
// it has that token. The plan is all that Result has by now, the checkout, as
// worktree.CheckoutID names it, and closing, the surfaces to close.
func (o *Operation) CheckPlan(checkout string, closing []surface.Open) error {
	planned := o.Result
	planned.DryRun = false
	plan, err := json.Marshal([]any{planned, checkout, surface.Keys(closing)})
	if err != nil {
		return err
	}

	digest := sha256.Sum256(plan)
	token := hex.EncodeToString(digest[:12])
	if o.Result.DryRun {
		o.Result.Confirmation = token
		return nil
	}
	if o.Token == nil || *o.Token != token {
		return Errorf(StaleConfirmation, "%s or its plan changed; preview again with --dry-run --json", o.Result.Worktree)
	}

	return nil
}

// Block records that a blocker keeps the command from acting.
func (o *Operation) Block(b Blocker) {
	o.Result.Blockers = append(o.Result.Blockers, b)
}

// Finish completes the result of the command, which failed with err unless that is nil.
func (o *Operation) Finish(err error) Result {
	r := &o.Result
	r.OK = err == nil
	if r.DryRun {
		r.CanProceed = &r.OK
	}
	if err == nil {
		return *r
	}

	r.Confirmation = "" // No token may confirm what cannot be done.
	r.Partial = r.Partial || r.WorkspacePresent || !reflect.ValueOf(r.Effects).IsZero()
	r.Error = o.codeOf(err)
	r.Message = err.Error()

	return *r
}

func (o *Operation) codeOf(err error) Code {
	if known, ok := errors.AsType[*Error](err); ok {
		return known.Code
	}
	if len(o.Result.Blockers) > 0 {
		return Blocked
	}
	if _, ok := errors.AsType[*surface.Error](err); ok {
		return SessionError
	}

	return OperationFailed
}

// Adopt takes over what another process did and found in the place of this one, and
// returns the error that it failed with.
func (o *Operation) Adopt(other Result) error {
	o.Result.Effects = other.Effects
	o.Result.Blockers = other.Blockers
	o.Result.Open = other.Open
	o.Result.Unsaved = other.Unsaved
	if other.Processes != nil {
		o.Result.Processes = other.Processes
	}
	if other.OK {
		return nil
	}

	return &Error{other.Error, other.Message}
}
