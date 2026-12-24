package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

const (
	// In the server's folder, the socket it reads requests from, and the file it
	// keeps locked while it runs.
	socketName = "server.sock"
	lockName   = "server.lock"

	// exchangeTimeout is how long a command waits for the server.
	exchangeTimeout = 5 * time.Second
)

// ask has the user's server, whose folder is in stateHome, an absolute path, do a
// with argument, and returns its reply. The first request that needs a server starts
// one.
//
// It changes the current directory while it runs, because the address of a socket
// must be short, and is then relative.
func ask(stateHome string, a action, argument string) (string, error) {
	folder, err := serverFolder(stateHome)
	if err != nil {
		return "", err
	}

	current, err := os.Open(".")
	if err != nil {
		return "", err
	}
	defer func() { _ = current.Close() }()

	if err := os.Chdir(folder); err != nil {
		return "", err
	}
	defer func() { _ = current.Chdir() }()

	needsServer := a == actionServe || a == actionIndex
	conn, err := connect(stateHome, needsServer)
	if errors.Is(err, errNotRunning) {
		return replyWithoutServer(a, argument)
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()

	reply, err := exchange(conn, a, argument)
	switch {
	case errors.Is(err, os.ErrDeadlineExceeded):
		return "", errTimedOut
	case errors.Is(err, io.EOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "", errors.New("server disconnected before replying. Check margin status")
	}

	return reply, err
}

var (
	errNotRunning = errors.New("no server is running")
	errTimedOut   = errors.New("server timed out. Check margin status before retrying")
)

func exchange(conn net.Conn, a action, argument string) (string, error) {
	if err := conn.SetDeadline(time.Now().Add(exchangeTimeout)); err != nil {
		return "", err
	}

	if err := writeRequest(conn, a, argument); err != nil {
		return "", err
	}

	return readReply(conn)
}

// replyWithoutServer replies to the requests that start no server when none runs, so
// that no document has a link.
func replyWithoutServer(a action, argument string) (string, error) {
	switch a {
	case actionList, actionCompletions:
		return "", nil
	case actionStatus, actionStop, actionForceStop:
		return "stopped", nil
	default:
		return "", fmt.Errorf("not registered: %s", argument)
	}
}

// serverFolder returns the folder of the server in stateHome, which it creates. Who
// can reach the server's socket can have it show any file of the user, so nobody else
// may have access to the folder.
func serverFolder(stateHome string) (string, error) {
	folder := filepath.Join(stateHome, "margin", "run")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}

	info, err := os.Lstat(folder)
	if err != nil {
		return "", err
	}

	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != os.Getuid() || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("expected a private directory owned by you: %s", folder)
	}

	return folder, nil
}

// connect connects to the server of the current directory. When none is running, it
// starts one if start is set, and else fails with errNotRunning.
func connect(stateHome string, start bool) (net.Conn, error) {
	for deadline := time.Now().Add(exchangeTimeout); time.Now().Before(deadline); {
		conn, err := net.DialTimeout("unix", socketName, exchangeTimeout)
		if err == nil {
			return conn, nil
		}
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}

		err = withLock(func(lock *os.File) error {
			if !start {
				return errNotRunning
			}

			return startServer(stateHome, lock)
		})
		if errors.Is(err, syscall.EWOULDBLOCK) {
			// Another command is starting the server, or the server is stopping.
			time.Sleep(25 * time.Millisecond)

			continue
		}
		if err != nil {
			return nil, err
		}
	}

	return nil, errTimedOut
}

// withLock calls f with the lock of the server, or fails with EWOULDBLOCK when
// another process has it. A server that f gives it to keeps it.
func withLock(f func(lock *os.File) error) error {
	lock, err := os.OpenFile(lockName, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}

	return f(lock)
}

// startServer starts the server of the current directory, which gets lock and
// outlives this process. Commands can connect as soon as this returns, since the
// server gets the socket too.
func startServer(stateHome string, lock *os.File) error {
	// A server that was killed leaves its socket.
	if err := os.Remove(socketName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	listener, err := net.ListenUnix("unix", &net.UnixAddr{
		Name: socketName,
		Net:  "unix",
	})
	if err != nil {
		return err
	}
	listener.SetUnlinkOnClose(false)
	defer func() { _ = listener.Close() }()

	socket, err := listener.File()
	if err != nil {
		return err
	}
	defer func() { _ = socket.Close() }()

	program, err := os.Executable()
	if err != nil {
		return err
	}

	server := exec.Command(program)
	server.Args = []string{"margin", serverCommand, stateHome}
	server.Env = serverEnviron()
	server.ExtraFiles = []*os.File{lock, socket} // lockDescriptor and socketDescriptor
	server.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	return server.Start()
}

// serverEnviron returns the variables that the server and the programs it runs need.
// It serves the user's later commands too, so it gets no others of the command that
// happens to start it.
func serverEnviron() []string {
	var environ []string
	for _, name := range []string{"HOME", "PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "LANG"} {
		if value, ok := os.LookupEnv(name); ok {
			environ = append(environ, name+"="+value)
		}
	}

	return environ
}
