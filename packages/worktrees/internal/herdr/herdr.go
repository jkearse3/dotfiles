// Package herdr is the Herdr driver: a worktree's surfaces are Herdr app
// spaces named with its label.
//
// It drives the Herdr desktop app's window through herdr-app and asks
// herdr-core's hc which space the calling terminal is in. A space belongs to a
// worktree only by having exactly the worktree's label as its name, so a
// space the user opened in the worktree's folder, or renamed, is left alone.
// Names are not unique: every space with the label belongs to the worktree.
// Spaces on other machines never belong to one, since their folders are not
// this machine's worktrees. Renaming a worktree renames its spaces with the
// app's space.rename command.
//
// With no Herdr window open, the app shows no spaces, so the driver reports
// none, except to StrictSurfacesOf, which says no window is open; creating a
// space then fails. The terminals of a closed window keep running in
// herdr-core, where the commands' check for programs running in a worktree
// still finds them.
package herdr

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"worktrees/internal/command"
	"worktrees/internal/messages"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// noWindowMessage is what herdr-app prints on stderr, after its own name,
// when no Herdr window is listening on its socket.
const noWindowMessage = "no Herdr window"

// spaceLabel is the herdr-core terminal label naming the app space a
// terminal is in.
const spaceLabel = "herdr.space"

// Driver drives Herdr app spaces as surfaces, in the Herdr window on this
// machine.
type Driver struct {
	// callerSpace asks hc once for the space this process's terminal is in.
	callerSpace func() string
}

var _ surface.Driver = (*Driver)(nil)

// NewDriver returns a Herdr driver. Creating it contacts no app.
func NewDriver() *Driver {
	return &Driver{callerSpace: sync.OnceValue(askCallerSpace)}
}

func (*Driver) AppID() string       { return "herdr" }
func (*Driver) AppName() string     { return "Herdr" }
func (*Driver) SurfaceNoun() string { return "space" }

// MaxLabelBytes reports no limit: none is known on Herdr space names, and the
// app accepts names longer than Rex does.
func (*Driver) MaxLabelBytes() (int, bool) { return 0, false }

func (d *Driver) SurfacesOf(worktrees []worktree.Worktree) ([]surface.Surface, error) {
	found, err := d.StrictSurfacesOf(worktrees)
	if _, ok := errors.AsType[*surface.NoWindowError](err); ok {
		return nil, nil
	}
	return found, err
}

func (*Driver) StrictSurfacesOf(worktrees []worktree.Worktree) ([]surface.Surface, error) {
	labels := map[string]bool{}
	for _, worktree := range worktrees {
		labels[worktree.Label] = true
	}

	spaces, err := localSpaces()
	if err != nil {
		return nil, err
	}
	var found []surface.Surface
	for _, space := range spaces {
		if labels[space.name] {
			found = append(found, surface.Surface{
				ID:    space.id,
				Label: space.name,
			})
		}
	}
	return found, nil
}

func (*Driver) Create(worktree worktree.Worktree) (surface.Surface, error) {
	// space.new also shows the new space. The running window may predate its
	// focus argument, so it is not passed.
	request := surface.RequestJSON(map[string]string{
		"name":   worktree.Label,
		"folder": worktree.Path,
	})
	created, err := herdrAppJSON("do", "space.new", request)
	if err != nil {
		return surface.Surface{}, err
	}
	spaceID := created.String("space")
	if spaceID == "" {
		return surface.Surface{}, fmt.Errorf("herdr-app space.new reported no space ID: %v", map[string]any(created))
	}
	return surface.Surface{
		ID:    spaceID,
		Label: worktree.Label,
	}, nil
}

func (*Driver) Focus(space surface.Surface) (bool, error) {
	request := surface.RequestJSON(map[string]string{"id": space.ID})
	if _, err := herdrAppJSON("do", "space.select", request); err != nil {
		return false, err
	}
	return true, nil
}

func (*Driver) Describe(space surface.Surface) (string, error) {
	spaces, err := localSpaces()
	if err != nil {
		return "", err
	}
	for _, listed := range spaces {
		if listed.id != space.ID {
			continue
		}
		var tabNames []string
		terminalCount := 0
		for _, tab := range listed.tabs {
			tabNames = append(tabNames, tab.name)
			terminalCount += tab.terminalCount
		}
		return fmt.Sprintf(
			"Herdr space %s: %s (%s), %s",
			space.Label,
			messages.CountedNoun(len(listed.tabs), "tab"),
			strings.Join(tabNames, ", "),
			messages.CountedNoun(terminalCount, "terminal"),
		), nil
	}
	return "", fmt.Errorf("the Herdr app has no space %s", space.ID)
}

func (d *Driver) HostsCaller() bool {
	return d.callerSpace() != ""
}

func (d *Driver) HoldsCaller(space surface.Surface) (bool, error) {
	return d.callerSpace() == space.ID, nil
}

func (*Driver) Close(space surface.Surface) error {
	request := surface.RequestJSON(map[string]any{
		"id":        space.ID,
		"confirmed": true,
	})
	_, err := herdrAppJSON("do", "space.close", request)
	return err
}

func (*Driver) Rename(space surface.Surface, label string) error {
	_, err := herdrAppJSON(renameArguments(space, label)...)
	return err
}

func (*Driver) RenameCommand(space surface.Surface, label string) string {
	return messages.ShellJoin(append([]string{"herdr-app"}, renameArguments(space, label)...)...)
}

// renameArguments returns the herdr-app arguments that rename SPACE LABEL.
// space.rename asks the person when given no name, and names the space after
// its first terminal's folder when given an empty one, so callers never pass
// an empty LABEL.
func renameArguments(space surface.Surface, label string) []string {
	request := surface.RequestJSON(map[string]string{
		"id":   space.ID,
		"name": label,
	})
	return []string{"do", "space.rename", request}
}

// tab is a tab of a Herdr space: its name as the app shows it and how many
// terminals it holds.
type tab struct {
	name          string
	terminalCount int
}

// space is a space of the Herdr window on this machine, from herdr-app ls.
type space struct {
	id   string
	name string
	tabs []tab
}

// localSpaces returns the Herdr window's spaces on this machine, failing with
// a *surface.NoWindowError when no window is open.
func localSpaces() ([]space, error) {
	listing, err := herdrAppJSON("ls")
	if err != nil {
		return nil, err
	}
	var spaces []space
	for _, record := range listing.List("spaces") {
		if !record.IsNull("machine") {
			continue
		}
		var tabs []tab
		for _, listed := range record.List("tabs") {
			tabs = append(tabs, tab{
				name:          listed.String("name"),
				terminalCount: len(listed.List("terminals")),
			})
		}
		spaces = append(spaces, space{
			id:   record.String("id"),
			name: record.String("name"),
			tabs: tabs,
		})
	}
	return spaces, nil
}

// askCallerSpace returns the ID of the Herdr space this process's terminal is
// in, or "" if none. The terminal is the one $HC_TERMINAL_ID names, and its
// space is its herdr.space label. herdr-core sets the variable in terminals
// outside the app too, and a program started from a Herdr terminal can carry
// it into another app, so a terminal hc cannot report, or one without the
// label, counts as outside the app rather than as a failure.
func askCallerSpace() string {
	address := os.Getenv("HC_TERMINAL_ID")
	if address == "" {
		return ""
	}
	result, err := command.Run(command.Spec{
		Name: "hc",
		Args: []string{"get", address, "--json"},
	})
	if err != nil || result.ExitCode != 0 {
		return ""
	}
	record, err := surface.ParseReply(result.Stdout)
	if err != nil {
		return ""
	}
	return record.Object("labels").String(spaceLabel)
}

// herdrAppJSON returns the JSON object herdr-app ARGS prints. It fails with a
// *surface.NoWindowError when no Herdr window is open, and otherwise when
// herdr-app fails or prints no JSON.
func herdrAppJSON(args ...string) (surface.Reply, error) {
	name := strings.Join(args[:min(2, len(args))], " ")
	result, err := command.Run(command.Spec{
		Name: "herdr-app",
		Args: args,
	})
	if err != nil {
		return nil, fmt.Errorf("could not run herdr-app: %w", err)
	}
	if result.ExitCode != 0 {
		if strings.Contains(result.Stderr, noWindowMessage) {
			return nil, &surface.NoWindowError{Message: "no Herdr window is open; open the Herdr app and run again"}
		}
		return nil, fmt.Errorf("herdr-app %s failed: %s", name, failureDetail(result))
	}
	reply, err := surface.ParseReply(result.Stdout)
	if err != nil {
		return nil, fmt.Errorf("herdr-app %s printed invalid JSON: %w", name, err)
	}
	return reply, nil
}

// failureDetail returns why a herdr-app call failed: the message of the
// {"error": MESSAGE} it replied, else its output.
func failureDetail(result command.Result) string {
	output := strings.TrimSpace(result.Stderr)
	if output == "" {
		output = strings.TrimSpace(result.Stdout)
	}
	if output == "" {
		return fmt.Sprintf("exited with %d", result.ExitCode)
	}
	if reply, err := surface.ParseReply(output); err == nil && reply.String("error") != "" {
		return reply.String("error")
	}
	return output
}
