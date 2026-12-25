package workspace

import (
	"errors"
	"slices"
	"strings"
)

// arguments is what those for jj workspace add say about where the workspace goes.
type arguments struct {
	name           string
	hasName        bool
	hasDestination bool
}

// longWithValue and shortWithValue are the options of jj workspace add that take a value.
var longWithValue = []string{
	"--name", "--revision", "--message", "--sparse-patterns",
	"--repository", "--at-operation", "--at-op", "--color", "--config", "--config-file",
}

const shortWithValue = "rmR"

// parse reads args the way jj does, and leaves it to jj to report what is wrong with
// them. It refuses the options that Add cannot work with.
func parse(args []string) (arguments, error) {
	var a arguments
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]

		option, value, hasValue := strings.Cut(arg, "=")
		var needsValue bool
		switch {
		case arg == "--":
			a.hasDestination = a.hasDestination || len(args) > 0
			return a, nil
		case !isOption(arg):
			a.hasDestination = true
			continue
		case strings.HasPrefix(arg, "-R") || strings.HasPrefix(arg, "--repository"):
			return arguments{}, errors.New("-R/--repository is not supported; run from inside the repository")
		case option == "--no-colocate":
			return arguments{}, errors.New("--no-colocate is not supported; jjx workspace add creates only colocated workspaces")
		case strings.HasPrefix(arg, "--"):
			needsValue = !hasValue && slices.Contains(longWithValue, option)
		default:
			// Of several letters, the first that takes a value has the rest as that.
			i := strings.IndexAny(arg, shortWithValue)
			needsValue = i == len(arg)-1
		}

		if needsValue && len(args) > 0 && !isOption(args[0]) {
			value, hasValue = args[0], true
			args = args[1:]
		}
		if option == "--name" && hasValue {
			a.name, a.hasName = value, true
		}
	}

	return a, nil
}

func isOption(arg string) bool {
	return strings.HasPrefix(arg, "-") && arg != "-"
}
