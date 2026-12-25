package command

import (
	"context"
	"io"
	"os/exec"
	"strings"
	"time"
)

// rexTimeout is how long `rex open` may take to reach the machine whose browser it
// opens.
const rexTimeout = 30 * time.Second

// openBrowser opens url in the user's browser, and prints what the opener says to
// log. browser is $BROWSER, and inRex says that a Rex terminal runs the command.
func openBrowser(url, browser string, inRex bool, log io.Writer) error {
	ctx := context.Background()
	command := openCommand(url, browser, inRex)
	if command[0] == "rex" {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, rexTimeout)
		defer cancel()
	}

	opener := exec.CommandContext(ctx, command[0], command[1:]...)
	opener.Stdout = log // Standard output has only the URL.
	opener.Stderr = log

	return opener.Run()
}

// openCommand returns the command that opens url. Rex sets $BROWSER in its terminals
// to a command that reaches the user's own machine, but a shell that an agent runs
// there lacks it.
func openCommand(url, browser string, inRex bool) []string {
	switch {
	case browser != "":
		if !strings.Contains(browser, "%s") {
			browser += " %s"
		}

		// The shell splits $BROWSER, which may quote the name of an app. Without these,
		// a URL has no character that means something to the shell, quoted or not.
		url = strings.NewReplacer("$", "%24", "&", "%26", ";", "%3B").Replace(url)

		return []string{"sh", "-c", strings.ReplaceAll(browser, "%s", url)}
	case inRex:
		return []string{"rex", "open", url}
	default:
		return []string{"open", url}
	}
}
