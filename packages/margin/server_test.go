package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
)

func TestReply(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	plan, other := filepath.Join(dir, "plan.md"), filepath.Join(dir, "other.md")
	clitest.WriteFile(t, plan, "# Plan\n")
	clitest.WriteFile(t, other, "# Other\n")
	s := newServer("http://localhost:1", t.TempDir(), "")

	urls := map[string]string{}
	for _, path := range []string{plan, other} {
		url, err := s.reply(actionServe, path)
		if err != nil || !strings.HasPrefix(url, "http://localhost:1/") {
			t.Fatalf("%s: got %q, %v", path, url, err)
		}
		urls[path] = url
	}

	for _, tt := range []struct {
		a              action
		argument, want string
	}{
		{actionServe, plan, urls[plan]},
		{actionOpenID, "@2", urls[other]},
		{actionPromptID, "@1", plan},
		{actionIndex, "", "http://localhost:1" + s.indexPath},
		{actionCompletions, "", "@2\tOther\n@1\tPlan"},
		{actionList, "80", listTable(s.documents.list(), 80)},
		{actionList, "", listDetails(s.documents.list(), s.origin)},
		{actionCloseID, "@2", ""},
		{actionForceStop, "", "stopped"},
	} {
		if got, err := s.reply(tt.a, tt.argument); got != tt.want || err != nil {
			t.Errorf("%s %s: got %q, %v; want %q", tt.a, tt.argument, got, err, tt.want)
		}
	}

	for _, tt := range []struct {
		a              action
		argument, want string
	}{
		{actionServe, dir, dir + " is not a file"},
		{actionServe, "plan.md", "plan.md is not a file"},
		{actionOpenID, "@2", "not registered: @2. Check margin list"},
		{actionPromptID, "@9", "not registered: @9. Check margin list"},
		{actionCloseID, "@2", "not registered: @2. Check margin list"},
		{actionClose, other, "not registered: " + other},
		{actionStop, "", "1 documents registered. Use margin stop --force to dismiss them and stop"},
		{"rename", "", errIncompatible.Error()},
	} {
		if got, err := s.reply(tt.a, tt.argument); err == nil || err.Error() != tt.want {
			t.Errorf("%s %s: got %q, %v; want the error %q", tt.a, tt.argument, got, err, tt.want)
		}
	}
}

// A document is closed by the path that the list shows, even when that has become a
// link to another document or is gone, and by any other path to it.
func TestReplyToClose(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	plan, other := filepath.Join(dir, "plan.md"), filepath.Join(dir, "other.md")
	alias := filepath.Join(t.TempDir(), "alias")
	link(t, dir, alias)
	clitest.WriteFile(t, other, "# Other\n")

	s := newServer("", t.TempDir(), "")
	kept := s.documents.register(other)
	for name, path := range map[string]string{
		"as listed":           plan,
		"through its folder":  filepath.Join(alias, "plan.md"),
		"with .. in the path": alias + "/../" + filepath.Base(dir) + "/plan.md",
	} {
		s.documents.register(plan)
		if _, err := s.reply(actionClose, path); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	s.documents.register(plan)
	link(t, other, plan)
	if _, err := s.reply(actionOpenID, s.documents.list()[0].id); err == nil {
		t.Error("the link of a file that was replaced still opens")
	}
	if _, err := s.reply(actionClose, plan); err != nil {
		t.Error(err)
	}
	if list := s.documents.list(); len(list) != 1 || list[0] != kept {
		t.Errorf("got %+v; want only the other document", list)
	}
}

// The server stops accepting pages at once, but finishes a comment that is on its
// way, and only then replies that it stopped.
func TestStopWaitsForAComment(t *testing.T) {
	t.Parallel()

	requests, pages := listen(t), listen(t)
	s := newServer("http://"+pages.Addr().String(), t.TempDir(), "")
	path := filepath.Join(t.TempDir(), "plan.md")
	clitest.WriteFile(t, path, "the plan\n")
	address := s.documents.register(path).url("")
	ended := make(chan error, 1)
	go func() { ended <- s.run(requests, pages) }()

	page, err := net.Dial("tcp", pages.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = page.Close() }()
	content := `{"action": "add", "comment": {"quote": "the plan", "body": "Why?"}}`
	if _, err := fmt.Fprintf(page, "POST %s?margin=comments HTTP/1.1\r\nHost: localhost\r\nContent-Length: %d\r\n\r\n%s",
		address, len(content), content[:len(content)-1]); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond) // Until the server reads it.

	command, err := net.Dial("tcp", requests.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := writeRequest(command, actionForceStop, ""); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		another, err := net.Dial("tcp", pages.Addr().String())
		if err != nil {
			break
		}
		_ = another.Close()
		if time.Since(start) > 2*time.Second {
			t.Fatal("the server still accepts pages")
		}
	}
	select {
	case err := <-ended:
		t.Fatalf("the server ended without the comment: %v", err)
	default:
	}

	if _, err := io.WriteString(page, content[len(content)-1:]); err != nil {
		t.Fatal(err)
	}
	if text, err := readReply(command); text != "stopped" || err != nil {
		t.Errorf("got the reply %q, %v", text, err)
	}
	if err := <-ended; err != nil {
		t.Error(err)
	}
	if comments, err := s.comments.read(path); len(comments) != 1 || err != nil {
		t.Errorf("got the comments %+v, %v", comments, err)
	}
}

// A request that is not one, or whose command is gone, does not end the server.
func TestServerOutlivesABadRequest(t *testing.T) {
	t.Parallel()

	requests, pages := listen(t), listen(t)
	s := newServer("http://"+pages.Addr().String(), t.TempDir(), "")
	ended := make(chan error, 1)
	go func() { ended <- s.run(requests, pages) }()

	for _, content := range []string{"", "GET / HTTP/1.1\r\n\r\n", "[2]\n", "[1,\"status\",\"\"]\n"} {
		command, err := net.Dial("tcp", requests.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(command, content); err != nil {
			t.Fatal(err)
		}
		_ = command.Close()
	}

	if got := send(t, "GET", s.origin+s.indexPath, ""); got.StatusCode != http.StatusOK {
		t.Errorf("got %s", got.Status)
	}
	command, err := net.Dial("tcp", requests.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if text, err := exchange(command, actionStop, ""); text != "stopped" || err != nil {
		t.Errorf("got the reply %q, %v", text, err)
	}
	if err := <-ended; err != nil {
		t.Error(err)
	}
}

// listen returns a listener on a free port of this machine.
func listen(t *testing.T) net.Listener {
	t.Helper()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	return listener
}
