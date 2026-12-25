// Package rextest stands in for Rex in tests.
package rextest

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jkearse3/dotfiles/packages/worktrees/internal/surface"
)

// LocalApp is the ID of the app on this machine that shows the sessions.
const LocalApp = "client:local"

// Server is a Rex server with sessions in memory. The zero value has none, and no app.
type Server struct {
	mu sync.Mutex
	// Sessions are in their order in Rex.
	Sessions []Session
	Apps     []App
	// Changes are the command lines that changed something, in order.
	Changes []string
	// Fail has the messages that command lines fail with, by what these start with.
	Fail map[string]string
	// OnKill is called with the ID of a session before it ends, if it is set.
	OnKill func(id string) `json:"-"`
	// PIDs are process groups that a Program sends Signal when it ends a session, by its
	// ID.
	PIDs   map[string]int
	Signal syscall.Signal
	// Caller is the process that had the Program end a session last.
	Caller int
}

// Session is a session with one tab that has two panes, both terminals, whose IDs are
// that of the session with /1 and /2 after it. The second one is focused.
type Session struct {
	ID, Label string
	// Dir is the working directory in the panes.
	Dir string
	// Owner is the app that shows the session, or "" for LocalApp.
	Owner string
}

// App is a Rex app that is connected to the server.
type App struct {
	ID, ConnectedAt string
	// Transport is "unix" for one on this machine.
	Transport string
	// State is "lost" once Rex cannot reach the app any more.
	State string
}

// New returns a server with an app on this machine and the sessions.
func New(sessions ...Session) *Server {
	return &Server{
		Sessions: sessions,
		Apps: []App{{
			ID:          LocalApp,
			ConnectedAt: "2026-01-01T00:00:00Z",
			Transport:   "unix",
		}},
	}
}

// Run answers the command line args as rex does.
func (s *Server) Run(args ...string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	line := strings.Join(args, " ")
	for start, message := range s.Fail {
		if strings.HasPrefix(line, start) {
			return "", surface.Errorf("rex %s failed: %s", strings.Join(args[:min(3, len(args))], " "), message)
		}
	}

	answer, err := s.answer(args)
	if err != nil {
		return "", surface.Errorf("rex %s failed: %w", args[0], err)
	}

	isChange := !slices.Contains([]string{"ls", "api", "block"}, args[0]) || strings.HasPrefix(line, "api call client.perform")
	if isChange {
		s.Changes = append(s.Changes, line)
	}

	output, err := json.Marshal(answer)

	return string(output), err
}

type object = map[string]any

func (s *Server) answer(args []string) (any, error) {
	parameters := object{}
	if len(args) == 4 && args[0] == "api" {
		if err := json.Unmarshal([]byte(args[3]), &parameters); err != nil {
			return nil, err
		}
	}

	switch {
	case matches(args, "ls", "--json"):
		sessions := []object{}
		for _, session := range s.Sessions {
			sessions = append(sessions, object{"session_id": session.ID, "label": session.Label})
		}
		return object{"sessions": sessions}, nil

	case matches(args, "new", "*", "--cwd", "*", "--json"):
		created := Session{
			ID:    fmt.Sprintf("new%d", len(s.Changes)),
			Label: args[1],
			Dir:   args[3],
		}
		s.Sessions = append(s.Sessions, created)
		return object{"session_id": created.ID, "initial_windows": []string{}}, checkLabel(created.Label)

	case matches(args, "kill", "*"):
		i, err := s.find(args[1])
		if err != nil {
			return nil, err
		}
		if s.OnKill != nil {
			s.OnKill(args[1])
		}
		s.Sessions = slices.Delete(s.Sessions, i, i+1)

	case matches(args, "session", "rename", "*", "*"):
		i, err := s.find(args[2])
		if err != nil {
			return nil, err
		}
		s.Sessions[i].Label = args[3]
		return nil, checkLabel(args[3])

	case matches(args, "session", "move", "*", "--after", "*"):
		from, err := s.find(args[2])
		if err != nil {
			return nil, err
		}
		moved := s.Sessions[from]
		s.Sessions = slices.Delete(s.Sessions, from, from+1)
		after, err := s.find(args[4])
		s.Sessions = slices.Insert(s.Sessions, after+1, moved)
		return nil, err

	case matches(args, "api", "call", "client.list", "*"):
		clients := []object{{"client_id": "client:cli", "connected_at": "2099", "info": object{"kind": "cli"}, "principal": object{"transport": "unix"}}}
		for _, app := range s.Apps {
			clients = append(clients, object{
				"client_id":        app.ID,
				"connected_at":     app.ConnectedAt,
				"connection_state": app.State,
				"info":             object{"kind": "app"},
				"principal":        object{"transport": app.Transport},
			})
		}
		return object{"clients": clients}, nil

	case matches(args, "api", "call", "client.perform", "*"):
		return object{"performed_by": parameters["client_id"]}, nil

	case matches(args, "api", "call", "session.view", "*"):
		i, err := s.find(fmt.Sprint(parameters["session_id"]))
		if err != nil {
			return nil, err
		}
		return viewOf(s.Sessions[i]), nil

	case matches(args, "block", "inspect", "*", "--json"):
		i, err := s.find(strings.Split(args[2], "/")[0])
		if err != nil {
			return nil, err
		}
		return object{"block": object{"owner": ownerOf(s.Sessions[i])}}, nil

	case matches(args, "block", "call", "-s", "*", "-b", "*", "process", "{}"):
		i, err := s.find(args[3])
		if err != nil {
			return nil, err
		}
		return object{"foreground": object{"cwd": s.Sessions[i].Dir}}, nil

	default:
		return nil, fmt.Errorf("unexpected %q", args)
	}

	return nil, nil
}

// matches tells whether args are those of pattern, where "*" stands for any.
func matches(args []string, pattern ...string) bool {
	return slices.EqualFunc(args, pattern, func(arg, want string) bool { return want == "*" || arg == want })
}

func (s *Server) find(id string) (int, error) {
	i := slices.IndexFunc(s.Sessions, func(session Session) bool { return session.ID == id })
	if i < 0 {
		return 0, fmt.Errorf("no session %s", id)
	}

	return i, nil
}

func checkLabel(label string) error {
	if len(label) > 128 {
		return fmt.Errorf("label must be at most 128 characters")
	}

	return nil
}

func ownerOf(session Session) string {
	return cmp.Or(session.Owner, LocalApp)
}

func viewOf(session Session) object {
	var blocks []object
	for _, pane := range []string{"/1", "/2"} {
		blocks = append(blocks, object{
			"block_id":     session.ID + pane,
			"creator_name": "com.superlogical.terminal",
			"owner":        ownerOf(session),
		})
	}

	return object{
		"active_window_id": "window:1",
		"windows": []object{{
			"window_id":        "window:1",
			"label":            "Window 1",
			"focused_block_id": session.ID + "/2",
			"layers":           []object{{"blocks": blocks}},
		}},
	}
}

// Shown is the change of showing the session on the app.
func Shown(app, session string) string {
	return fmt.Sprintf(`api call client.perform {"action":"session.select","args":{"session_id":%q},"client_id":%q,"origin":"cli"}`, session, app)
}

// CheckLabels fails the test unless the sessions have exactly these labels, in order.
func (s *Server) CheckLabels(t *testing.T, want ...string) {
	t.Helper()

	var got []string
	for _, session := range s.Sessions {
		got = append(got, session.Label)
	}
	if !slices.Equal(got, want) {
		t.Errorf("Rex has the sessions %q; want %q", got, want)
	}
}

// CheckChanges fails the test unless exactly these command lines changed something.
func (s *Server) CheckChanges(t *testing.T, want ...string) {
	t.Helper()

	if !slices.Equal(s.Changes, want) {
		t.Errorf("rex was run with %q; want %q", s.Changes, want)
	}
}
