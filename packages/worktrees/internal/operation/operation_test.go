package operation_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// Scripts depend on these names, and on fields that have an empty list and not nothing.
func TestResultJSON(t *testing.T) {
	t.Parallel()

	for want, result := range map[string]operation.Result{
		`{"command":"open","ok":true,"dry_run":false,"blockers":[],"effects":{},"partial":false}`: {Command: "open", OK: true},
		`{"command":"rename","ok":true,"dry_run":false,"worktree":"r/a","path":"/a","blockers":[],` +
			`"effects":{"renamed_from":"r/b","relabeled":[]},"partial":false,"adopted":[],"failed_sessions":[]}`: {
			Command: "rename", OK: true, Worktree: "r/a", Path: "/a", Adopted: []string{}, FailedSessions: []string{},
			Effects: operation.Effects{RenamedFrom: "r/b", Relabeled: []string{}},
		},
		`{"command":"remove","ok":false,"dry_run":true,"apps":["rex"],"sessions_to_close":[],"close":false,"current":"c","destination":"d",` +
			`"deletes_ignored_files":true,"confirmation":"t","can_proceed":false,"blockers":["open_sessions","running_processes","unsaved_work"],` +
			`"open":["s"],"processes":[{"pid":1,"command":"zsh","cwd":"/a"}],"unsaved":["x"],` +
			`"effects":{"registered":"r","created":true,"created_sessions":["s"],"focused":["s"],"reset":true,"closed":["s"],"removed":true},` +
			`"partial":true,"workspace_present":true,"sessions":[{"app":"rex","id":"s","created":true,"focused":null}],"error":"blocked","message":"<no>"}`: {
			Command: "remove", DryRun: true, Apps: []string{"rex"}, SessionsToClose: []string{}, Close: new(false), Current: "c", Destination: "d",
			DeletesIgnoredFiles: true, Confirmation: "t", CanProceed: new(false),
			Blockers: []operation.Blocker{operation.OpenSessions, operation.RunningProcesses, operation.UnsavedWork},
			Open:     []string{"s"}, Processes: []process.Process{{PID: 1, Command: "zsh", Dir: "/a"}}, Unsaved: []string{"x"},
			Effects: operation.Effects{
				Registered: "r", Created: true, CreatedSessions: []string{"s"}, Focused: []string{"s"},
				Reset: true, Closed: []string{"s"}, Removed: true,
			},
			Partial: true, WorkspacePresent: true, Sessions: []operation.Session{{App: "rex", ID: "s", IsCreated: true}},
			Error: operation.Blocked, Message: "<no>",
		},
	} {
		if got, err := json.Marshal(result); string(got) != want || err != nil {
			t.Errorf("got %s, %v\nwant %s", got, err, want)
		}
	}
}

func TestCheckPlan(t *testing.T) {
	t.Parallel()

	rex, other := &surface.App{ID: "rex"}, &surface.App{ID: "other"}
	open := func(app *surface.App, id string) surface.Open {
		return surface.Open{App: app, Surface: surface.Surface{ID: id}}
	}
	base := func() (operation.Operation, string, []surface.Open) {
		var o operation.Operation
		o.Result.Command = "close"
		o.SetTarget(worktree.Worktree{Repository: "r", Name: "a", Path: "/a"})
		return o, "1/2", []surface.Open{open(rex, "1"), open(rex, "2")}
	}

	preview, checkout, closing := base()
	preview.Result.DryRun = true
	if err := preview.CheckPlan(checkout, closing); err != nil {
		t.Fatal(err)
	}
	token := preview.Result.Confirmation

	for name, tt := range map[string]struct {
		change func(o *operation.Operation, checkout *string, closing *[]surface.Open)
		want   bool
	}{
		"the same plan":       {func(*operation.Operation, *string, *[]surface.Open) {}, true},
		"with JSON":           {func(o *operation.Operation, _ *string, _ *[]surface.Open) { o.JSON = true }, true},
		"in another order":    {func(_ *operation.Operation, _ *string, c *[]surface.Open) { (*c)[0], (*c)[1] = (*c)[1], (*c)[0] }, true},
		"another command":     {func(o *operation.Operation, _ *string, _ *[]surface.Open) { o.Result.Command = "remove" }, false},
		"another worktree":    {func(o *operation.Operation, _ *string, _ *[]surface.Open) { o.Result.Worktree = "r/b" }, false},
		"another path":        {func(o *operation.Operation, _ *string, _ *[]surface.Open) { o.Result.Path = "/b" }, false},
		"another folder":      {func(_ *operation.Operation, checkout *string, _ *[]surface.Open) { *checkout = "1/3" }, false},
		"one session less":    {func(_ *operation.Operation, _ *string, c *[]surface.Open) { *c = (*c)[:1] }, false},
		"that of another app": {func(_ *operation.Operation, _ *string, c *[]surface.Open) { (*c)[0].App = other }, false},
		"an option":           {func(o *operation.Operation, _ *string, _ *[]surface.Open) { o.Result.Close = new(true) }, false},
		"no token":            {func(o *operation.Operation, _ *string, _ *[]surface.Open) { o.Token = nil }, false},
	} {
		o, checkout, closing := base()
		o.Token = &token
		tt.change(&o, &checkout, &closing)

		err := o.CheckPlan(checkout, closing)
		if (err == nil) != tt.want || o.Result.Confirmation != "" {
			t.Errorf("%s: got %v, and the token %q", name, err, o.Result.Confirmation)
		}
	}
}

func TestFinish(t *testing.T) {
	t.Parallel()

	rexFailure := fmt.Errorf("created r/a: %w", surface.Errorf("no server"))
	for name, tt := range map[string]struct {
		result  operation.Result
		err     error
		code    operation.Code
		partial bool
	}{
		"success":                      {operation.Result{Effects: operation.Effects{Reset: true}}, nil, "", false},
		"a known failure":              {operation.Result{}, fmt.Errorf("no: %w", operation.Errorf(operation.StaleConfirmation, "stale")), operation.StaleConfirmation, false},
		"a blocker":                    {operation.Result{Blockers: []operation.Blocker{operation.UnsavedWork}}, errors.New("refusing"), operation.Blocked, false},
		"a failure of the app":         {operation.Result{Effects: operation.Effects{Closed: []string{"s"}}}, rexFailure, operation.SessionError, true},
		"another failure":              {operation.Result{}, errors.New("no"), operation.OperationFailed, false},
		"something that is not known":  {operation.Result{Partial: true}, errors.New("no"), operation.OperationFailed, true},
		"a worktree that is not ready": {operation.Result{WorkspacePresent: true}, errors.New("no"), operation.OperationFailed, true},
	} {
		tt.result.Confirmation = "token"
		o := operation.Operation{Result: tt.result}

		got := o.Finish(tt.err)
		if got.OK != (tt.err == nil) || got.Error != tt.code || got.Partial != tt.partial || got.CanProceed != nil || (got.Confirmation == "") != (tt.err != nil) {
			t.Errorf("%s: got %+v", name, got)
		}
		if tt.err != nil && got.Message != tt.err.Error() {
			t.Errorf("%s: got %s", name, got.Message)
		}

		o.Result.DryRun = true
		if got := o.Finish(tt.err); got.CanProceed == nil || *got.CanProceed != (tt.err == nil) {
			t.Errorf("%s: got %+v for a preview", name, got)
		}
	}
}

func TestAdopt(t *testing.T) {
	t.Parallel()

	var o operation.Operation
	o.Result.Worktree = "r/a"
	other := operation.Operation{Result: operation.Result{
		Effects:   operation.Effects{Closed: []string{"s"}},
		Blockers:  []operation.Blocker{operation.RunningProcesses},
		Processes: []process.Process{{PID: 1}},
		Open:      []string{"s2"},
		Unsaved:   []string{"x"},
	}}

	err := o.Adopt(other.Finish(errors.New("refusing")))
	got := o.Finish(err)
	if got.Worktree != "r/a" || got.Error != operation.Blocked || got.Message != "refusing" || !got.Partial ||
		len(got.Effects.Closed)*len(got.Blockers)*len(got.Processes)*len(got.Open)*len(got.Unsaved) != 1 {
		t.Errorf("got %+v", got)
	}

	// One that did not get to look at them says nothing about the processes.
	other.Result.Processes = nil
	if err := o.Adopt(other.Finish(nil)); err != nil {
		t.Error(err)
	}
	if len(o.Result.Processes) != 1 {
		t.Errorf("got the processes %+v", o.Result.Processes)
	}
}
