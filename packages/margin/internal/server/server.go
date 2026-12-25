// Package server is the server that serves the pages, and how a command asks it for
// something.
package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
	"github.com/jkearse3/dotfiles/packages/margin/internal/comment"
	"github.com/jkearse3/dotfiles/packages/margin/internal/document"
)

// Command is the name of the hidden command that calls Run. Ask starts the server with
// it, and gives it stateHome.
const Command = "__server"

// The descriptors that startServer gives the server.
const (
	lockDescriptor   = 3
	socketDescriptor = 4
)

// server gives documents their links and serves the pages. There is one for each
// user.
type server struct {
	origin      string // where its pages are, such as http://localhost:61008
	indexPath   string // the secret path of the list of documents
	mermaidPath string
	documents   document.Registry
	comments    comment.Store
}

func newServer(origin, stateHome, mermaidPath string) *server {
	return &server{
		origin:      origin,
		indexPath:   "/-/documents/" + rand.Text(),
		mermaidPath: mermaidPath,
		comments:    comment.Store{StateHome: stateHome},
	}
}

// Run is the process that startServer starts. It runs until a request stops
// it.
func Run(stateHome, mermaidPath string) error {
	// The lock says that this server runs, so it ends with the process, and the
	// programs the server runs must not keep it.
	lock := os.NewFile(lockDescriptor, lockName)
	syscall.CloseOnExec(lockDescriptor)
	defer func() { _ = lock.Close() }()

	socket := os.NewFile(socketDescriptor, socketName)
	requests, err := net.FileListener(socket)
	if err := errors.Join(err, socket.Close()); err != nil {
		return err
	}
	defer func() { _ = os.Remove(socketName) }()

	// Only this machine can connect. Its address says localhost, which `rex open`
	// makes work on the machine that a remote session is used from.
	pages, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(pages.Addr().String())
	if err != nil {
		return err
	}

	return newServer("http://localhost:"+port, stateHome, mermaidPath).run(requests, pages)
}

const (
	// A browser may connect without a request, or send only part of one. It does
	// not keep the server from stopping for longer than this.
	readTimeout = 3 * time.Second

	// drainTimeout is how long the server waits for its last pages when it stops,
	// less than the command waits.
	drainTimeout = 4 * time.Second
)

// run serves the pages, and replies to requests until one stops the server. It
// takes one request at a time, so that no document gets a link while it stops.
func (s *server) run(requests, pages net.Listener) error {
	web := &http.Server{
		Handler:     s.handler(),
		ReadTimeout: readTimeout,
	}
	defer func() { _ = web.Close() }()
	go func() { _ = web.Serve(pages) }()

	for {
		conn, err := requests.Accept()
		if err != nil {
			return err
		}

		_ = conn.SetDeadline(time.Now().Add(exchangeTimeout))
		a, argument, err := readRequest(conn)
		var text string
		if err == nil {
			text, err = s.reply(a, argument)
		}

		stops := err == nil && (a == ActionStop || a == ActionForceStop)
		if stops {
			_ = requests.Close()
			drain, cancel := context.WithTimeout(context.Background(), drainTimeout)
			_ = web.Shutdown(drain)
			cancel()
		}

		// The command may be gone, which is no reason to retire the links.
		_ = writeReply(conn, text, err)
		_ = conn.Close()
		if stops {
			return nil
		}
	}
}

// reply does a with argument and returns the text of the reply. For a request to stop
// the server, it only says whether it may.
func (s *server) reply(a Action, argument string) (string, error) {
	switch a {
	case ActionServe:
		if !filepath.IsAbs(argument) || !document.IsFile(argument) {
			return "", fmt.Errorf("%s is not a file", argument)
		}

		return s.documents.Register(argument).URL(s.origin), nil
	case ActionOpenID, ActionPromptID:
		d, ok := s.documents.Find(document.HasID(argument))
		switch {
		case !ok:
			return "", errNoID(argument)
		case !d.IsAvailable():
			return "", fmt.Errorf("file unavailable: %s", d.Path)
		case a == ActionPromptID:
			return d.Path, nil
		}

		return d.URL(s.origin), nil
	case ActionIndex:
		return s.origin + s.indexPath, nil
	case ActionList:
		if argument == "" {
			return listDetails(s.documents.List(), s.origin), nil
		}

		width, err := strconv.Atoi(argument)
		if err != nil {
			return "", err
		}

		return listTable(s.documents.List(), width), nil
	case ActionCompletions:
		var lines []string
		for _, d := range s.documents.List() {
			lines = append(lines, d.ID+"\t"+escapeControls(d.Title()))
		}

		return strings.Join(lines, "\n"), nil
	case ActionClose:
		// The file may have become a link to another document since.
		if !s.documents.Remove(document.HasPath(argument)) && !s.documents.Remove(document.HasPath(realpath.Resolve(argument))) {
			return "", fmt.Errorf("not registered: %s", argument)
		}

		return "", nil
	case ActionCloseID:
		if !s.documents.Remove(document.HasID(argument)) {
			return "", errNoID(argument)
		}

		return "", nil
	case ActionStatus:
		return fmt.Sprintf("running (PID %d) %s — %d registered", os.Getpid(), s.origin, len(s.documents.List())), nil
	case ActionStop:
		if count := len(s.documents.List()); count > 0 {
			return "", fmt.Errorf("%d documents registered. Use margin stop --force to dismiss them and stop", count)
		}

		return "stopped", nil
	case ActionForceStop:
		return "stopped", nil
	default:
		return "", errIncompatible
	}
}

func errNoID(id string) error {
	return fmt.Errorf("not registered: %s. Check margin list", id)
}
