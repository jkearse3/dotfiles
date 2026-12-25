// Command worktrees manages the jj worktrees that the user works in, and the sessions
// of the terminal app that they are open in. README.md describes them.
package main

import (
	"os"
	"path/filepath"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/command"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/registry"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
)

func main() {
	cli.Main(command.New(command.Env{
		Dir:      realpath.Getwd,
		Registry: findRegistry,
		Apps:     []*surface.App{rex.App(os.Getenv("REX_BLOCK"), rex.Run)},
		Detach:   command.Detach,
		IsOrphan: command.IsOrphan,
		Notify:   command.Notify,
	}))
}

// findRegistry returns the registry in the user's folder for configuration.
func findRegistry() (registry.File, error) {
	config := os.Getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(config) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}

		config = filepath.Join(home, ".config")
	}

	return registry.File(filepath.Join(config, "worktrees", "repositories.json")), nil
}
