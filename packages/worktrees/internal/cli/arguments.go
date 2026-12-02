package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"worktrees/internal/messages"
)

// argument is one positional argument of a command, as its help and
// completion show it.
type argument struct {
	name       string
	help       string
	isOptional bool
	// complete offers its values in shell completion; nil offers none.
	complete completer
}

// usageWord returns how the command's usage line names the argument:
// its name, in brackets when it is optional.
func (a argument) usageWord() string {
	if a.isOptional {
		return "[" + a.name + "]"
	}
	return a.name
}

// usageError is a command line COMMAND cannot act on, such as an unknown
// flag or a missing argument. Main prints its message and points to
// COMMAND's help, exiting 2.
type usageError struct {
	command *cobra.Command
	message string
}

func (e *usageError) Error() string { return e.message }

// checkArguments fails with a usage error of COMMAND unless ARGS, its
// positional words, give every required argument of ARGUMENTS and no more
// words than ARGUMENTS has.
func checkArguments(command *cobra.Command, arguments []argument, args []string) error {
	var required []string
	for _, wanted := range arguments {
		if !wanted.isOptional {
			required = append(required, wanted.name)
		}
	}
	if len(args) < len(required) {
		return &usageError{
			command: command,
			message: "missing " + messages.Joined(required[len(args):], "and"),
		}
	}
	if len(args) > len(arguments) {
		return &usageError{
			command: command,
			message: fmt.Sprintf("unexpected argument %q", args[len(arguments)]),
		}
	}
	return nil
}

// argumentValues matches ARGS, positional words checkArguments accepted, to
// ARGUMENTS: required arguments are filled first, and the words left over
// fill optional ones in order, so rename's [OLD] NEW given one word takes it
// as NEW. It returns each given argument's value by its name.
func argumentValues(arguments []argument, args []string) map[string]string {
	optionalLeft := len(args)
	for _, wanted := range arguments {
		if !wanted.isOptional {
			optionalLeft--
		}
	}

	values := map[string]string{}
	next := 0
	for _, wanted := range arguments {
		if wanted.isOptional {
			if optionalLeft == 0 {
				continue
			}
			optionalLeft--
		}
		values[wanted.name] = args[next]
		next++
	}
	return values
}

// choicesValue is a flag that may be repeated, each time with one of
// CHOICES, collecting the values given in order.
type choicesValue struct {
	values  *[]string
	choices []string
}

func (v *choicesValue) String() string { return strings.Join(*v.values, ",") }
func (v *choicesValue) Type() string   { return "string" }

func (v *choicesValue) Set(text string) error {
	if !slices.Contains(v.choices, text) {
		return fmt.Errorf("choose %s", messages.Joined(v.choices, "or"))
	}
	*v.values = append(*v.values, text)
	return nil
}
