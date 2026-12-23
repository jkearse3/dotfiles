package cli

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/spf13/cobra"
)

// scriptCommand is the hidden command that prints a program's completion script
// for fish or zsh, which its build installs: NAME __completion SHELL. The script
// asks the program for candidates on every Tab, through Cobra's own hidden
// __complete, so it depends only on the program's name.
const scriptCommand = "__completion"

// writeScript prints root's completion script for shell.
func writeScript(root *cobra.Command, shell string) error {
	var script string
	var err error
	switch shell {
	case "fish":
		script, err = fishScript(root)
	case "zsh":
		script, err = zshScript(root)
	default:
		err = fmt.Errorf("no completion script for %q", shell)
	}
	if err != nil {
		return err
	}

	_, err = io.WriteString(root.OutOrStdout(), script)

	return err
}

func fishScript(root *cobra.Command) (string, error) {
	var script bytes.Buffer
	if err := root.GenFishCompletion(&script, true); err != nil {
		return "", err
	}

	return completeDirsInFish(script.String())
}

func zshScript(root *cobra.Command) (string, error) {
	var script bytes.Buffer
	if err := root.GenZshCompletion(&script); err != nil {
		return "", err
	}

	return completeDirsInZsh(script.String())
}

// The lines of Cobra's fish script that offer every file when a CLI asks for
// directories only (cobra.ShellCompDirectiveFilterDirs).
const cobraFishFallback = `    if test $filefilter -eq 1; or test $dirfilter -eq 1
`

// Directories keep the --option= typed before them, because fish replaces the whole
// word.
const fishDirs = `    if test $dirfilter -eq 1
        set -l option (string match -r -- '^-[^=]*=' (commandline -ct))
        set --global %s "$option"(__fish_complete_directories)
        return 0
    end
    if test $filefilter -eq 1
`

// The variable Cobra's fish script offers candidates from, named after the CLI.
var fishCandidates = regexp.MustCompile(`set --global (__\w+_comp_results) `)

// completeDirsInFish makes script, Cobra's fish completion script, offer
// only directories for an argument that asks for them. It fails when Cobra's script
// no longer has the lines it replaces, so a Cobra update cannot silently bring
// the files back.
func completeDirsInFish(script string) (string, error) {
	candidates := fishCandidates.FindStringSubmatch(script)
	if candidates == nil || strings.Count(script, cobraFishFallback) != 1 {
		return "", fmt.Errorf("cobra's fish script changed; update completeDirsInFish to match it")
	}

	return strings.Replace(script, cobraFishFallback, fmt.Sprintf(fishDirs, candidates[1]), 1), nil
}

// completeDirsInZsh does the same for script, Cobra's zsh completion script,
// whose `_files -/` offers files when no directory matches.
func completeDirsInZsh(script string) (string, error) {
	const cobraDirs = "'*:dirname:_files -/'"
	if strings.Count(script, cobraDirs) != 1 {
		return "", fmt.Errorf("cobra's zsh script changed; update completeDirsInZsh to match it")
	}

	return strings.Replace(script, cobraDirs, "'*:dirname:_path_files -/'", 1), nil
}
