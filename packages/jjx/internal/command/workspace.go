package command

import (
	"fmt"

	"github.com/spf13/cobra"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/checkout"
	"github.com/jkearse3/dotfiles/packages/jjx/internal/workspace"
)

func newRemove() *cobra.Command {
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "remove [PATH]",
		Short: "remove a workspace that jj workspace add created",
		Long: `Remove the workspace that PATH is in, which defaults to the current directory. It has
to be one that jj workspace add created. Its changes stay in the repository, as jj
takes a snapshot first, but ignored files are deleted.`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: cli.CompleteDir,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := cli.Dir(args)
			if err != nil {
				return err
			}
			root, err := checkout.AddedRoot(dir)
			if err != nil {
				return err
			}
			name, err := workspace.Remove(root, dryRun, progressStreams(cmd))
			if err != nil {
				return err
			}

			verb := "removed"
			if dryRun {
				verb = "would remove"
			}

			return printLines(cmd, fmt.Sprintf("%s jj workspace %s at %s", verb, name, root))
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "print what would be removed without removing it")

	return cmd
}
