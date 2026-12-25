// Command jjx adds commands for Jujutsu workflows. README.md describes them.
package main

import (
	"os"
	"time"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	fzf "github.com/jkearse3/dotfiles/packages/go-fzf"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/command"
)

func main() {
	cli.Main(command.New(command.Env{
		Dir:           os.Getwd,
		WorkspaceRoot: os.Getenv("JJ_WORKSPACE_ROOT"),
		Pick:          fzf.Pick,
		Now:           time.Now,
	}))
}
