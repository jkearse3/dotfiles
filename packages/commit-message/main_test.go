package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

// run gives the program message as its input.
func run(message string, args ...string) clitest.Result {
	cmd := newCommand()
	cmd.SetIn(strings.NewReader(message))

	return clitest.Run(cmd, args...)
}

func TestFormatCommand(t *testing.T) {
	t.Parallel()

	const message = "subject\n\nSome prose that is longer than seventy-two characters in this one long line."
	for _, tt := range []struct {
		args []string
		want string
	}{
		{
			[]string{"format"},
			"subject\n\nSome prose that is longer than seventy-two characters in this one long\nline.\n",
		},
		{
			[]string{"format", "--body-width", "1"},
			"subject\n\n" + strings.ReplaceAll(message[len("subject\n\n"):], " ", "\n") + "\n",
		},
		{
			[]string{"format", "--body-width", "40"},
			"subject\n\nSome prose that is longer than\nseventy-two characters in this one long\nline.\n",
		},
	} {
		if got, want := run(message, tt.args...), (clitest.Result{Stdout: tt.want}); got != want {
			t.Errorf("%q: got %+v; want %+v", tt.args, got, want)
		}
	}
}

func TestValidateCommand(t *testing.T) {
	t.Parallel()

	const message = "Add a thing\n\nCloses #1\n"
	for _, tt := range []struct {
		args     []string
		problems []string
	}{
		{nil, nil},
		{[]string{"--subject-width", "11", "--body-width", "9"}, nil},
		{[]string{"--subject-width", "10"}, []string{"line 1: subject is 11 characters (max 10)"}},
		{[]string{"--body-width", "8"}, []string{"line 3: body/footer line is 9 characters (max 8)"}},
		{[]string{"--conventional"}, []string{"line 1: subject must use the form type(scope)!: description"}},
		{[]string{"--require-footer", "Closes #1"}, nil},
		{
			[]string{"--require-body", "--require-footer", "Cc: A, B", "--require-footer", "Cc: C"},
			[]string{"required footer is missing: Cc: A, B", "required footer is missing: Cc: C", "body is required"},
		},
	} {
		var want clitest.Result
		if len(tt.problems) > 0 {
			want.Status = 1
			want.Stderr = "commit-message: commit description validation failed:\n- " + strings.Join(tt.problems, "\n- ") + "\n"
		}

		if got := run(message, slices.Concat([]string{"validate"}, tt.args)...); got != want {
			t.Errorf("%q: got %+v; want %+v", tt.args, got, want)
		}
	}
}

func TestValidateCommandDefaultWidths(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("x", 73)
	got := run(long+"\n\n"+long, "validate")
	want := clitest.Result{
		Status: 1,
		Stderr: "commit-message: commit description validation failed:\n" +
			"- line 1: subject is 73 characters (max 72)\n" +
			"- line 3: body/footer line is 73 characters (max 72)\n",
	}
	if got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestWidthIsAPositiveNumber(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{
		{"format", "--body-width", "0"},
		{"validate", "--body-width", "-1"},
		{"validate", "--subject-width", "wide"},
	} {
		got := run("subject", args...)
		if got.Status != 2 || got.Stdout != "" || !strings.HasSuffix(got.Stderr, ": must be a positive integer\n") {
			t.Errorf("%q: got %+v", args, got)
		}
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		args []string
		want []string
	}{
		{[]string{""}, []string{"format", "validate"}},
		{[]string{"format", ""}, nil},
		{[]string{"format", "--"}, []string{"--body-width", "--help"}},
		{[]string{"format", "--body-width", ""}, nil},
		{[]string{"validate", "--"}, []string{
			"--body-width", "--conventional", "--help", "--require-body", "--require-footer", "--subject-width",
		}},
		{[]string{"validate", "--require-footer", ""}, nil},
	} {
		candidates, directive := clitest.Complete(t, newCommand(), tt.args...)

		var got []string
		for _, candidate := range candidates {
			name, description, _ := strings.Cut(candidate, "\t")
			if description == "" {
				t.Errorf("%q: %s has no description", tt.args, name)
			}
			got = append(got, name)
		}
		if !slices.Equal(got, tt.want) || directive != cobra.ShellCompDirectiveNoFileComp {
			t.Errorf("%q: got %q, %d; want %q", tt.args, got, directive, tt.want)
		}
	}
}
