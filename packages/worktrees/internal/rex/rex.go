// Package rex opens worktrees in sessions of Rex, through the rex command.
//
// All that ties a session to a worktree is its label. Several sessions can have the
// same one, and then all belong to the worktree.
package rex

import (
	"cmp"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strings"

	jj "github.com/jkearse3/dotfiles/packages/go-jj"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	shell "github.com/jkearse3/dotfiles/packages/go-shell"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/english"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/worktree"
)

// App returns Rex as this program can use it. block is the ID of the pane that the
// program runs in, which Rex has in REX_BLOCK, or "" outside of Rex. run runs rex with
// args and returns what it prints, as Run does.
func App(block string, run func(args ...string) (string, error)) *surface.App {
	return &surface.App{
		ID:   "rex",
		Name: "Rex",
		Noun: "session",
		// Rex allows 128 characters, which are never more than the bytes.
		MaxLabelBytes: 128,
		Driver: driver{
			block: block,
			run:   run,
		},
	}
}

// Run runs the rex on PATH with args and returns what it prints.
func Run(args ...string) (string, error) {
	output, err := exec.Command("rex", args...).Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		command := strings.Join(args[:min(3, len(args))], " ")
		message := cmp.Or(strings.TrimSpace(string(exit.Stderr)), exit.Error())
		return "", surface.Errorf("rex %s failed: %s", command, message)
	}
	if err != nil {
		return "", surface.Errorf("could not run rex: %w", err)
	}

	return string(output), nil
}

type driver struct {
	block string
	run   func(args ...string) (string, error)
}

// A session is listed by its ID and label. What it shows is a view.
type session struct {
	ID    string  `json:"session_id"`
	Label *string `json:"label"`
}

// view is what a session shows: windows, which the user sees as tabs, with blocks, which
// are its panes.
type view struct {
	ActiveWindow string `json:"active_window_id"`
	Windows      []struct {
		ID           string `json:"window_id"`
		Label        string `json:"label"`
		FocusedBlock string `json:"focused_block_id"`
		Layers       []struct {
			Blocks []block `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

type block struct {
	ID string `json:"block_id"`
	// Creator is terminalCreator for a terminal.
	Creator string `json:"creator_name"`
	// Owner is the ID of the client that shows the block, or "".
	Owner string `json:"owner"`
}

const terminalCreator = "com.superlogical.terminal"

// blocks returns the panes of all tabs.
func (v view) blocks() []block {
	var blocks []block
	for _, w := range v.Windows {
		for _, layer := range w.Layers {
			blocks = append(blocks, layer.Blocks...)
		}
	}

	return blocks
}

// focused returns the focused pane of the active tab.
func (v view) focused() (block, bool) {
	for _, w := range v.Windows {
		if w.ID != v.ActiveWindow {
			continue
		}

		for _, b := range v.blocks() {
			if b.ID == w.FocusedBlock {
				return b, true
			}
		}
	}

	return block{}, false
}

// client is a program that is connected to the Rex server, such as the app.
type client struct {
	ID          string `json:"client_id"`
	ConnectedAt string `json:"connected_at"`
	State       string `json:"connection_state"`
	Info        struct {
		Kind string `json:"kind"`
	} `json:"info"`
	Principal struct {
		Transport string `json:"transport"`
	} `json:"principal"`
}

func (d driver) Surfaces(worktrees []worktree.Worktree) (map[string][]surface.Surface, error) {
	labels := map[string]bool{}
	for _, w := range worktrees {
		labels[w.Label()] = true
	}

	sessions, err := d.sessions()
	if err != nil {
		return nil, err
	}

	found := map[string][]surface.Surface{}
	for _, s := range sessions {
		if !labels[s.Label] {
			continue
		}
		if s.ID == "" {
			return nil, surface.Errorf("Rex listed a session %s without an ID", s.Label)
		}

		found[s.Label] = append(found[s.Label], s)
	}

	return found, nil
}

func (d driver) Create(w worktree.Worktree) (surface.Surface, error) {
	created, err := ask[session](d, "new", w.Label(), "--cwd", w.Path, "--json")
	if err == nil && created.ID == "" {
		err = surface.Errorf("rex new reported no session ID")
	}
	if err != nil {
		return surface.Surface{}, err
	}

	return surface.Surface{
		ID:    created.ID,
		Label: w.Label(),
	}, nil
}

// Place moves created just below the session of the main checkout.
func (d driver) Place(created surface.Surface, w worktree.Worktree) error {
	checkout, err := jj.MainCheckout(w.Path)
	if err != nil {
		return err
	}

	target, err := d.checkoutSession(checkout, created)
	if err != nil || target == "" {
		return err
	}

	_, err = d.run("session", "move", created.ID, "--after", target)

	return err
}

func (d driver) Focus(s surface.Surface) (bool, error) {
	client, err := d.localClient()
	if err != nil || client == "" {
		return false, err
	}

	return true, d.selectSession(client, s.ID)
}

func (d driver) Describe(s surface.Surface) (string, error) {
	v, err := d.view(s.ID)
	if err != nil {
		return "", err
	}

	labels := make([]string, len(v.Windows))
	for i, w := range v.Windows {
		labels[i] = w.Label
	}

	return "Rex session " + s.Label + ": " + english.Count(len(labels), "tab") +
		" (" + strings.Join(labels, ", ") + "), " + english.Count(len(v.blocks()), "pane"), nil
}

func (d driver) HostsCaller() bool { return d.block != "" }

func (d driver) HoldsCaller(s surface.Surface) (bool, error) {
	if d.block == "" {
		return false, nil
	}

	v, err := d.view(s.ID)
	if err != nil {
		return false, err
	}

	return slices.ContainsFunc(v.blocks(), func(b block) bool { return b.ID == d.block }), nil
}

// ReturnToCheckout does nothing unless caller shows this program's pane in the app on
// this machine. The app itself then chooses what to show once the session is closed.
func (d driver) ReturnToCheckout(caller surface.Surface, checkout string) error {
	v, err := d.view(caller.ID)
	if err != nil {
		return err
	}

	pane, ok := v.focused()
	if !ok || pane.ID != d.block {
		return nil
	}

	clients, err := d.localClients()
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(clients, func(c client) bool { return c.ID == pane.Owner }) {
		return nil
	}

	target, err := d.checkoutSession(checkout, caller)
	if err != nil || target == "" {
		return err
	}

	return d.selectSession(pane.Owner, target)
}

func (d driver) Close(s surface.Surface) error {
	_, err := d.run("kill", s.ID)
	return err
}

func (d driver) Rename(s surface.Surface, label string) error {
	_, err := d.run(renameArgs(s, label)...)
	return err
}

func (d driver) RenameCommand(s surface.Surface, label string) string {
	return shell.Command(append([]string{"rex"}, renameArgs(s, label)...)...)
}

func renameArgs(s surface.Surface, label string) []string {
	return []string{"session", "rename", s.ID, label}
}

// checkoutSession returns the ID of the session of the main checkout, or "" unless there
// is exactly one: its focused pane is a terminal where a program works in the folder
// checkout. The label says nothing, as the user chose it. except is a session of a
// worktree, whose others do not count either.
func (d driver) checkoutSession(checkout string, except surface.Surface) (string, error) {
	sessions, err := d.sessions()
	if err != nil {
		return "", err
	}

	var found string
	for _, s := range sessions {
		if s.ID == except.ID || s.Label == except.Label {
			continue
		}

		dir, err := d.focusedDir(s.ID)
		if err != nil {
			return "", err
		}
		if dir == "" || realpath.Resolve(dir) != checkout {
			continue
		}
		if found != "" {
			return "", nil
		}

		found = s.ID
	}

	return found, nil
}

// focusedDir returns the working directory of the program that has the focused pane of
// the session, or "" when that is no terminal.
func (d driver) focusedDir(session string) (string, error) {
	v, err := d.view(session)
	if err != nil {
		return "", err
	}

	pane, ok := v.focused()
	if !ok || pane.Creator != terminalCreator {
		return "", nil
	}

	type process struct {
		Foreground struct {
			Dir string `json:"cwd"`
		} `json:"foreground"`
	}
	p, err := ask[process](d, "block", "call", "-s", session, "-b", pane.ID, "process", "{}")

	return p.Foreground.Dir, err
}

// localClient returns the ID of the app on this machine to show a session in, or ""
// when it is not running. Of several, it is the one with this program's pane, and
// outside of Rex the one that was connected last.
func (d driver) localClient() (string, error) {
	clients, err := d.localClients()
	if err != nil || len(clients) == 0 {
		return "", err
	}

	if len(clients) == 1 || d.block == "" {
		newest := slices.MaxFunc(clients, func(a, b client) int { return cmp.Compare(a.ConnectedAt, b.ConnectedAt) })
		return newest.ID, nil
	}

	type inspection struct {
		Block block `json:"block"`
	}
	pane, err := ask[inspection](d, "block", "inspect", d.block, "--json")
	if err != nil {
		return "", err
	}

	owner := pane.Block.Owner
	if !slices.ContainsFunc(clients, func(c client) bool { return c.ID == owner }) {
		return "", surface.Errorf("cannot identify the Rex app that owns the calling pane")
	}

	return owner, nil
}

// localClients returns the apps on this machine that are connected to the server.
func (d driver) localClients() ([]client, error) {
	type list struct {
		Clients []client `json:"clients"`
	}
	all, err := call[list](d, "client.list", struct{}{})

	return slices.DeleteFunc(all.Clients, func(c client) bool {
		return c.State == "lost" || c.Info.Kind != "app" || c.Principal.Transport != "unix"
	}), err
}

func (d driver) selectSession(client, session string) error {
	_, err := call[struct{}](d, "client.perform", map[string]any{
		"client_id": client,
		"action":    "session.select",
		"args":      map[string]string{"session_id": session},
		"origin":    "cli",
	})

	return err
}

// sessions returns the sessions of all worktrees and all others. It fails if one could
// be that of a worktree without showing it, as in the output of another version of Rex:
// then nothing must be removed because no session has it open.
func (d driver) sessions() ([]surface.Surface, error) {
	type list struct {
		Sessions []session `json:"sessions"`
	}
	all, err := ask[list](d, "ls", "--json")
	if err != nil {
		return nil, err
	}
	if all.Sessions == nil {
		return nil, surface.Errorf("rex ls returned no session list")
	}

	sessions := make([]surface.Surface, len(all.Sessions))
	for i, s := range all.Sessions {
		if s.Label == nil {
			return nil, surface.Errorf("rex ls returned a session without a label")
		}

		sessions[i] = surface.Surface{
			ID:    s.ID,
			Label: *s.Label,
		}
	}

	return sessions, nil
}

func (d driver) view(session string) (view, error) {
	return call[view](d, "session.view", map[string]string{"session_id": session})
}

// call has the Rex server run method with the parameters, and returns its answer.
func call[T any](d driver, method string, parameters any) (T, error) {
	request, err := json.Marshal(parameters)
	if err != nil {
		var none T
		return none, surface.Errorf("could not ask Rex: %w", err)
	}

	return ask[T](d, "api", "call", method, string(request))
}

// ask runs rex with args, and returns the JSON that it prints as a T.
func ask[T any](d driver, args ...string) (T, error) {
	var answer T
	output, err := d.run(args...)
	if err != nil {
		return answer, err
	}

	if err := json.Unmarshal([]byte(output), &answer); err != nil {
		return answer, surface.Errorf("rex %s printed invalid JSON: %w", args[0], err)
	}

	return answer, nil
}
