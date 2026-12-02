// Command worktrees manages reusable jj worktrees of registered repositories,
// each opened in Rex sessions and Herdr app spaces. See package cli.
package main

import (
	"os"

	"worktrees/internal/cli"
)

func main() {
	os.Exit(cli.Main())
}
