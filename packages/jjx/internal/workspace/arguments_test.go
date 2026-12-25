package workspace

import (
	"strings"
	"testing"
)

// jj workspace add has to read the same arguments the same way.
func TestParse(t *testing.T) {
	t.Parallel()

	named := func(name string) arguments {
		return arguments{
			name:    name,
			hasName: true,
		}
	}
	destination := arguments{hasDestination: true}

	for _, test := range []struct {
		args string
		want arguments
	}{
		{"", arguments{}},
		{"../w", destination},
		{"--name w", named("w")},
		{"--name=w", named("w")},
		{"--name=", named("")},
		{"--name a --name b", named("b")},
		{"--name w --message m -r @ --sparse-patterns full", named("w")},
		{"--name w --config a=b --at-op @ --color never", named("w")},
		{"-r @ -m text", arguments{}},
		{"-r@ -mtext", arguments{}},
		{"-m text ../w", destination},
		{"-mtext ../w", destination},
		{"--message=text ../w", destination},
		{"--quiet ../w", destination},
		{"-vm text", arguments{}},
		{"-", destination},
		{"-r -", arguments{}},
		{"-- --name", destination},
		{"--", arguments{}},
		{"--name -x", arguments{}},
		{"--name", arguments{}},
		{"-- -R", destination},
		{"-- --no-colocate", destination},
	} {
		got, err := parse(strings.Fields(test.args))
		if got != test.want || err != nil {
			t.Errorf("%q: got %+v, %v; want %+v", test.args, got, err, test.want)
		}
	}
}

func TestParseRefuses(t *testing.T) {
	t.Parallel()

	for args, option := range map[string]string{
		"-R x":              "-R/--repository",
		"-Rx":               "-R/--repository",
		"w --repository x":  "-R/--repository",
		"--repository=x":    "-R/--repository",
		"--no-colocate w":   "--no-colocate",
		"--no-colocate=yes": "--no-colocate",
		"-m --no-colocate":  "--no-colocate",
	} {
		if _, err := parse(strings.Fields(args)); err == nil || !strings.HasPrefix(err.Error(), option+" is not supported") {
			t.Errorf("%q: got %v", args, err)
		}
	}
}
