package rextest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// stateVariable has the path of the file that keeps the server between runs of rex.
const stateVariable = "REXTEST_STATE"

// Program is a server that programs reach by running rex.
type Program struct {
	// Dir has rex, and is to be on their PATH.
	Dir string
	// Env has the variables for them.
	Env   []string
	state string
}

// Install makes the test binary rex for other programs, with a server like s. TestMain
// has to call Main first.
func (s *Server) Install(t *testing.T) Program {
	t.Helper()

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.Symlink(binary, filepath.Join(dir, "rex")); err != nil {
		t.Fatal(err)
	}

	state := filepath.Join(dir, "state.json")
	p := Program{
		Dir:   dir,
		Env:   []string{stateVariable + "=" + state},
		state: state,
	}
	if err := save(state, s); err != nil {
		t.Fatal(err)
	}

	return p
}

// Server returns the server as it is now.
func (p Program) Server(t *testing.T) *Server {
	t.Helper()

	s, err := load(p.state)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

// EndWithSession has the server end the process group pid when the session ends, as the
// terminal in it does.
func (p Program) EndWithSession(t *testing.T, session string, pid int) {
	t.Helper()

	p.signalAtEnd(t, session, pid, syscall.SIGHUP)
}

// InterruptAtEnd has the server interrupt the process group pid, as Ctrl-C does, while
// it ends the session, which then takes a second.
func (p Program) InterruptAtEnd(t *testing.T, session string, pid int) {
	t.Helper()

	p.signalAtEnd(t, session, pid, syscall.SIGINT)
}

func (p Program) signalAtEnd(t *testing.T, session string, pid int, signal syscall.Signal) {
	t.Helper()

	s := p.Server(t)
	s.PIDs = map[string]int{session: pid}
	s.Signal = signal
	if err := save(p.state, s); err != nil {
		t.Fatal(err)
	}
}

// Main is rex if the test binary was started as that, and otherwise does nothing.
func Main() {
	if filepath.Base(os.Args[0]) != "rex" {
		return
	}

	output, err := runSaved(os.Getenv(stateVariable), os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err) //nolint:forbidigo // This is a program.
		os.Exit(1)
	}

	fmt.Println(output) //nolint:forbidigo // This is a program.
	os.Exit(0)
}

func runSaved(state string, args []string) (string, error) {
	s, err := load(state)
	if err != nil {
		return "", err
	}

	var saveErr error
	s.OnKill = func(session string) {
		pid, ok := s.PIDs[session]
		if !ok {
			return
		}

		s.Caller = os.Getppid()
		saveErr = save(state, s)         // The signal may end this program too.
		_ = syscall.Kill(-pid, s.Signal) // It may have ended by itself.
		if s.Signal == syscall.SIGINT {
			time.Sleep(time.Second)
		}
	}

	output, err := s.Run(args...)
	if err := errors.Join(err, saveErr); err != nil {
		return "", err
	}

	return output, save(state, s)
}

func load(state string) (*Server, error) {
	content, err := os.ReadFile(state)
	if err != nil {
		return nil, err
	}

	var s Server
	err = json.Unmarshal(content, &s)

	return &s, err
}

// save replaces the file at once, as a test may read it meanwhile.
func save(state string, s *Server) error {
	content, err := json.Marshal(s)
	if err != nil {
		return err
	}

	if err := os.WriteFile(state+".new", content, 0o644); err != nil {
		return err
	}

	return os.Rename(state+".new", state)
}
