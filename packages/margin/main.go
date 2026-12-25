// Command margin shows Markdown files as pages in the browser, where the reader can
// comment on passages, and prints the comments for a coding agent.
//
// One server for each user serves all pages. The first command that needs it starts
// it, and it runs until `margin stop`. README.md describes how the parts work.
package main

import (
	"os"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	"github.com/jkearse3/dotfiles/packages/margin/internal/command"
)

// mermaidPath is the script that draws Mermaid diagrams in the browser. The build
// sets it.
var mermaidPath string

func main() {
	cli.Main(command.New(command.Env{
		Dir:         os.Getwd,
		MermaidPath: mermaidPath,
	}))
}
