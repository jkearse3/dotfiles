// Package rex is the Rex driver: a worktree's surfaces are the Rex sessions
// labeled with its label.
//
// It drives the Rex server through the rex command on PATH. Sessions carry no
// metadata but their label, so a session belongs to a worktree only by
// having exactly the worktree's label. Labels are not unique: every session
// with the label belongs to the worktree. Renaming a worktree relabels its
// sessions with rex session rename.
package rex

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"worktrees/internal/command"
	"worktrees/internal/messages"
	"worktrees/internal/surface"
	"worktrees/internal/worktree"
)

// Driver drives Rex sessions as surfaces, shown in the Rex Mac app connected
// on this machine.
type Driver struct{}

var _ surface.Driver = Driver{}

func (Driver) AppID() string       { return "rex" }
func (Driver) AppName() string     { return "Rex" }
func (Driver) SurfaceNoun() string { return "session" }

// MaxLabelBytes is 128: Rex refuses a longer label for rex new and rex
// session rename with "label must be at most 128 characters", and a label
// within 128 bytes fits whichever of the two Rex counts.
func (Driver) MaxLabelBytes() (int, bool) { return 128, true }

func (d Driver) SurfacesOf(worktrees []worktree.Worktree) ([]surface.Surface, error) {
	return d.StrictSurfacesOf(worktrees)
}

func (Driver) StrictSurfacesOf(worktrees []worktree.Worktree) ([]surface.Surface, error) {
	labels := map[string]bool{}
	for _, worktree := range worktrees {
		labels[worktree.Label] = true
	}

	listing, err := rexJSON("ls", "--json")
	if err != nil {
		return nil, err
	}
	var found []surface.Surface
	for _, session := range listing.List("sessions") {
		label := session.String("label")
		if labels[label] {
			found = append(found, surface.Surface{
				ID:    session.String("session_id"),
				Label: label,
			})
		}
	}
	return found, nil
}

func (Driver) Create(worktree worktree.Worktree) (surface.Surface, error) {
	created, err := rexJSON("new", worktree.Label, "--cwd", worktree.Path, "--json")
	if err != nil {
		return surface.Surface{}, err
	}
	sessionID := created.String("session_id")
	if sessionID == "" {
		return surface.Surface{}, fmt.Errorf("rex new reported no session ID: %v", map[string]any(created))
	}
	return surface.Surface{
		ID:    sessionID,
		Label: worktree.Label,
	}, nil
}

func (Driver) Focus(session surface.Surface) (bool, error) {
	clientID, found, err := localAppClient()
	if err != nil || !found {
		return false, err
	}

	request := surface.RequestJSON(map[string]any{
		"client_id": clientID,
		"action":    "session.select",
		"args":      map[string]string{"session_id": session.ID},
		"origin":    "cli",
	})
	if _, err := rexJSON("api", "call", "client.perform", request); err != nil {
		return false, err
	}
	return true, nil
}

func (Driver) Describe(session surface.Surface) (string, error) {
	view, err := sessionView(session)
	if err != nil {
		return "", err
	}
	windows := view.List("windows")
	var windowLabels []string
	paneCount := 0
	for _, window := range windows {
		windowLabels = append(windowLabels, window.String("label"))
		for _, layer := range window.List("layers") {
			paneCount += len(layer.List("blocks"))
		}
	}
	return fmt.Sprintf(
		"Rex session %s: %s (%s), %s",
		session.Label,
		messages.CountedNoun(len(windows), "tab"),
		strings.Join(windowLabels, ", "),
		messages.CountedNoun(paneCount, "pane"),
	), nil
}

// HostsCaller reports whether $REX_BLOCK is set, as Rex sets it in each
// terminal it runs.
func (Driver) HostsCaller() bool {
	return os.Getenv("REX_BLOCK") != ""
}

// HoldsCaller reports whether SESSION shows the block $REX_BLOCK names, the
// ID of the block of the terminal this process runs in.
func (Driver) HoldsCaller(session surface.Surface) (bool, error) {
	blockID := os.Getenv("REX_BLOCK")
	if blockID == "" {
		return false, nil
	}
	view, err := sessionView(session)
	if err != nil {
		return false, err
	}
	for _, window := range view.List("windows") {
		for _, layer := range window.List("layers") {
			for _, block := range layer.List("blocks") {
				if block.String("block_id") == blockID {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func (Driver) Close(session surface.Surface) error {
	_, err := rex("kill", session.ID)
	return err
}

func (Driver) Rename(session surface.Surface, label string) error {
	_, err := rex(renameArguments(session, label)...)
	return err
}

func (Driver) RenameCommand(session surface.Surface, label string) string {
	return messages.ShellJoin(append([]string{"rex"}, renameArguments(session, label)...)...)
}

// renameArguments returns the rex arguments that relabel SESSION LABEL.
func renameArguments(session surface.Surface, label string) []string {
	return []string{"session", "rename", session.ID, label}
}

// sessionView returns what SESSION shows: its windows, each with layers of
// blocks. Windows are tabs, and blocks are panes.
func sessionView(session surface.Surface) (surface.Reply, error) {
	request := surface.RequestJSON(map[string]string{"session_id": session.ID})
	return rexJSON("api", "call", "session.view", request)
}

// localAppClient returns the Rex Mac app connected to the server over its
// local socket, the newest when several are, and whether there is one. An
// app connected over Tailscale runs on another machine, where showing the
// session would not reach the user at this one.
func localAppClient() (string, bool, error) {
	listing, err := rexJSON("api", "call", "client.list", "{}")
	if err != nil {
		return "", false, err
	}
	var newest surface.Reply
	for _, client := range listing.List("clients") {
		if client.Object("info").String("kind") != "app" || client.Object("principal").String("transport") != "unix" {
			continue
		}
		if newest == nil || client.String("connected_at") > newest.String("connected_at") {
			newest = client
		}
	}
	if newest == nil {
		return "", false, nil
	}
	return newest.String("client_id"), true, nil
}

func rexJSON(args ...string) (surface.Reply, error) {
	output, err := rex(args...)
	if err != nil {
		return nil, err
	}
	reply, err := surface.ParseReply(output)
	if err != nil {
		return nil, fmt.Errorf("rex %s printed invalid JSON: %w", args[0], err)
	}
	return reply, nil
}

func rex(args ...string) (string, error) {
	result, err := command.Run(command.Spec{
		Name: "rex",
		Args: args,
	})
	if err != nil {
		return "", fmt.Errorf("could not run rex: %w", err)
	}
	if result.ExitCode != 0 {
		message := strings.TrimSpace(result.Stderr)
		if message == "" {
			message = fmt.Sprintf("exited with %d", result.ExitCode)
		}
		return "", errors.New("rex " + strings.Join(args[:min(3, len(args))], " ") + " failed: " + message)
	}
	return result.Stdout, nil
}
