// Command jjx adds commands for Jujutsu workflows. README.md describes them.
package main

import (
	"os"
	"time"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/command"
)

func main() {
	cli.Main(command.New(command.Env{
		Dir:           os.Getwd,
		WorkspaceRoot: os.Getenv("JJ_WORKSPACE_ROOT"),
		Pick:          command.Pick,
		Now:           time.Now,
	}))
}
