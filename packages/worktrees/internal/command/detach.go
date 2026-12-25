package command

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"
)

// Output is what a program printed.
type Output struct{ Stdout, Stderr string }

// Detach runs this program with args so that it goes on when the terminal is closed and
// ends this process, and waits for it. Ctrl-C ends both, but lets a program that the
// other one is running finish, since jj would leave a part of the folder.
func Detach(args ...string) (output Output, err error) {
	program, err := os.Executable()
	if err != nil {
		return Output{}, err
	}

	// Unlike pipes, files take what it prints also when nobody reads it any more.
	stdout, err := unnamedFile()
	if err != nil {
		return Output{}, err
	}
	defer func() { _ = stdout.Close() }()

	stderr, err := unnamedFile()
	if err != nil {
		return Output{}, err
	}
	defer func() { _ = stderr.Close() }()

	ctx := context.Background()
	if !signal.Ignored(os.Interrupt) { // A script has its jobs in the background ignore it.
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
	}

	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Args[0] = "worktrees"
	cmd.Dir = "/" // The current directory may be deleted.
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	runErr := cmd.Run()
	if ctx.Err() != nil {
		interruptSelf()
	}

	output.Stdout, err = contentOf(stdout)
	if err != nil {
		return output, errors.Join(runErr, err)
	}

	output.Stderr, err = contentOf(stderr)

	return output, errors.Join(runErr, err)
}

// interruptSelf ends this process by the signal of Ctrl-C. Only then does a shell stop
// the loop or script that runs it too.
func interruptSelf() {
	signal.Reset(os.Interrupt)
	_ = syscall.Kill(os.Getpid(), syscall.SIGINT)
	time.Sleep(time.Second) // The signal may take a moment.
}

// unnamedFile returns a new file that is gone once it is closed.
func unnamedFile() (*os.File, error) {
	file, err := os.CreateTemp("", "worktrees-*")
	if err != nil {
		return nil, err
	}

	return file, os.Remove(file.Name())
}

func contentOf(file *os.File) (string, error) {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	content, err := io.ReadAll(file)

	return string(content), err
}

// IsOrphan tells whether the process that started this one has ended.
func IsOrphan() bool { return os.Getppid() == 1 }

// Notify shows the user a message without a terminal.
func Notify(message string) {
	// As an argument, the message is no part of the script.
	const script = "on run argv\n" +
		"display notification (item 1 of argv) with title \"Worktrees\"\n" +
		"end run"
	_ = exec.Command("/usr/bin/osascript", "-e", script, message).Run() // Nobody is left to tell.
}
