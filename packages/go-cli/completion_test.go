package cli_test

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestCompletionScripts(t *testing.T) {
	t.Parallel()

	cwd := t.TempDir()
	if err := os.Mkdir(filepath.Join(cwd, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, "notes.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		shell, line string
		want        map[string]string
	}{
		{"fish", "demo ", commands},
		{"fish", "demo enter ", map[string]string{"sub/": "Directory"}},
		{"fish", "demo enter no", nil},
		{"fish", "demo enter --from ", map[string]string{"sub/": "Directory"}},
		{"fish", "demo enter --from=", map[string]string{"--from=sub/": "Directory"}},
		{"fish", "demo greet no", nil},
		{"zsh", "demo ", commands},
		{"zsh", "demo enter ", map[string]string{"sub": ""}},
		{"zsh", "demo enter no", nil},
		{"zsh", "demo enter --from ", map[string]string{"sub": ""}},
		{"zsh", "demo greet no", nil},
	} {
		t.Run(tt.shell+" "+tt.line, func(t *testing.T) {
			t.Parallel()

			if got := completeIn(t, tt.shell, cwd, tt.line); !maps.Equal(got, tt.want) {
				t.Errorf("got %q; want %q", got, tt.want)
			}
		})
	}
}

var commands = map[string]string{
	"enter":  long,
	"fail":   "fail -- on purpose",
	"greet":  "say hello",
	"group":  "group commands",
	"refuse": "fail in its own way",
	"set-up": "fail before it runs",
}

func TestCompletionScriptNeedsAKnownShell(t *testing.T) {
	t.Parallel()

	want := clitest.Result{
		Status: 1,
		Stderr: "demo: no completion script for \"bash\"\n",
	}
	if got := clitest.Run(newDemo(), "__completion", "bash"); got != want {
		t.Errorf("got %+v; want %+v", got, want)
	}
}

// completeIn returns what a real shell, fish or zsh, offers in cwd for the last
// word of line, each candidate with its description.
func completeIn(t *testing.T, shell, cwd, line string) map[string]string {
	t.Helper()

	home := t.TempDir()
	program := clitest.Install(t)
	script := clitest.Run(newDemo(), "__completion", shell).Stdout
	files := map[string]string{"demo.fish": script}
	args := []string{"--no-config", "--command", completeInFish, filepath.Join(home, "demo.fish"), line}
	if shell == "zsh" {
		files = map[string]string{"_demo": script, "setup.zsh": setUpZsh}
		args = []string{"-f", "-c", completeInZsh, "zsh", line}
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(home, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "HOME="+home, "PATH="+filepath.Dir(program)+":"+os.Getenv("PATH"))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v: %s", shell, err, output)
	}

	offered := map[string]string{}
	for candidate := range strings.Lines(string(output)) {
		text, description, _ := strings.Cut(strings.TrimSuffix(candidate, "\n"), "\t")
		offered[text] = description
	}

	return offered
}

const completeInFish = `
set -g fish_complete_path
source $argv[1]
complete --do-complete $argv[2]
`

// completeInZsh types a line and Tab into a second zsh, which only completes on a
// terminal, and prints the candidates that one saves.
const completeInZsh = `
zmodload zsh/zpty
zpty shell zsh -f
zpty -w shell 'source $HOME/setup.zsh'
zpty -r -m shell output '*<ready>*'
zpty -n -w shell "$1"$'\t'
zpty -r -m shell output '*<done>*'
zpty -d shell
[[ ! -e $HOME/offered ]] || print -rn -- "$(<$HOME/offered)"$'\n'
`

// setUpZsh wraps compadd, which every completion function adds its candidates
// with, to save each one and the description beside it. A call with -O, -A, or -D
// only asks which candidates match. Without list-grouped off, zsh shows candidates
// with the same description on one line. COLUMNS keeps it from cutting long
// descriptions off, and only holds when set right before completing.
const setUpZsh = `
PS1= PS2=
fpath=($HOME $fpath)
autoload -Uz compinit
compinit -D -u
zstyle ':completion:*' list-grouped false

function compadd {
  local -a saved_texts saved_lines
  local saved_name saved_i
  for (( saved_i = 1; saved_i <= $#; saved_i++ )); do
    case ${@[saved_i]} in
      (-[OAD]*) builtin compadd "$@"; return ;;
      (-d) saved_name=${@[saved_i+1]} ;;
      (-|--) break ;;
    esac
  done

  [[ -z $saved_name ]] || saved_lines=("${(@P)saved_name}")
  builtin compadd -O saved_texts -D saved_lines "$@"
  for (( saved_i = 1; saved_i <= $#saved_texts; saved_i++ )); do
    print -r -- "${saved_texts[saved_i]}"$'\t'"${${(M)saved_lines[saved_i]:#* -- *}#* -- }"
  done >> $HOME/offered

  builtin compadd "$@"
}

function complete-and-tell {
  COLUMNS=4000
  _main_complete
  print '<done>'
}
zle -C complete-and-tell complete-word complete-and-tell
bindkey '^I' complete-and-tell
print '<ready>'
`
