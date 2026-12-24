package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

// run gives the program stdin and a vocabulary where every letter from a to d is a
// token, and so is "ab".
func run(t *testing.T, stdin string, args ...string) clitest.Result {
	t.Helper()

	cmd := newCommand(writeVocabulary(t, "YQ== 0\nYg== 1\nYw== 2\nZA== 3\nYWI= 4\n"))
	cmd.SetIn(strings.NewReader(stdin))

	return clitest.Run(cmd, args...)
}

func write(t *testing.T, name, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestCommand(t *testing.T) {
	t.Parallel()

	one, two := write(t, "one", "abc"), write(t, `<ü> "2"`, "abcd")
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"a file": {
			[]string{one},
			one + ": 2 reference tokens (o200k_base)\n",
		},
		"an empty file": {
			[]string{os.DevNull},
			os.DevNull + ": 0 reference tokens (o200k_base)\n",
		},
		"two files": {
			[]string{one, two},
			one + ": 2 reference tokens (o200k_base)\n" +
				two + ": 3 reference tokens (o200k_base)\n" +
				"total: 5 reference tokens (o200k_base)\n",
		},
		"files and standard input": {
			[]string{one, "-", two},
			one + ": 2 reference tokens (o200k_base)\n" +
				"stdin: 1 reference tokens (o200k_base)\n" +
				two + ": 3 reference tokens (o200k_base)\n" +
				"total: 6 reference tokens (o200k_base)\n",
		},
		"JSON": {
			[]string{"--json", "-"},
			`{"encoding":"o200k_base","inputs":[{"name":"stdin","count":1}],"total":1}` + "\n",
		},
		"JSON of files": {
			[]string{one, two, "--json"},
			`{"encoding":"o200k_base","inputs":[{"name":"` + one + `","count":2},{"name":"` +
				strings.ReplaceAll(two, `"`, `\"`) + `","count":3}],"total":5}` + "\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if got, want := run(t, "ab", tt.args...), (clitest.Result{Stdout: tt.want}); got != want {
				t.Errorf("got %+v; want %+v", got, want)
			}
		})
	}
}

// It prints no count when it cannot give all of them.
func TestCommandFails(t *testing.T) {
	t.Parallel()

	good, binary := write(t, "good", "a"), write(t, "binary", "a\xff")
	missing := filepath.Join(t.TempDir(), "missing")
	for name, tt := range map[string]struct {
		args   []string
		status int
		stderr string
	}{
		"no file":               {nil, 2, "requires at least 1 arg(s), only received 0"},
		"standard input twice":  {[]string{"-", good, "-"}, 2, "standard input (-) may be specified at most once"},
		"missing file":          {[]string{good, missing}, 1, "open " + missing + ": no such file or directory"},
		"folder":                {[]string{filepath.Dir(good)}, 1, "read " + filepath.Dir(good) + ": is a directory"},
		"file that is no text":  {[]string{good, binary}, 1, binary + " is not UTF-8 text"},
		"input that is no text": {[]string{"-"}, 1, "stdin is not UTF-8 text"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := run(t, "\xff", tt.args...)
			if got.Status != tt.status || got.Stdout != "" || !strings.HasSuffix(got.Stderr, "token-count: "+tt.stderr+"\n") {
				t.Errorf("got %+v; want %+v", got, tt)
			}
		})
	}
}

func TestCommandNeedsItsVocabulary(t *testing.T) {
	t.Parallel()

	want := clitest.Result{
		Status: 1,
		Stderr: "token-count: read the vocabulary: open missing: no such file or directory\n",
	}
	if got := clitest.Run(newCommand("missing"), os.DevNull); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

func TestCompletion(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{{""}, {"--json", ""}, {"a", "b"}} {
		candidates, directive := clitest.Complete(t, newCommand(""), args...)
		if len(candidates) > 0 || directive != cobra.ShellCompDirectiveDefault {
			t.Errorf("%q: got %q, %d; want files", args, candidates, directive)
		}
	}

	candidates, _ := clitest.Complete(t, newCommand(""), "--")
	if got := strings.Join(candidates, "\n"); !strings.HasPrefix(got, "--help\t") || !strings.Contains(got, "\n--json\t") {
		t.Errorf("options: got %q", got)
	}
}
