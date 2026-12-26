// Command run-isolated runs a foreground check in disposable state on macOS.
package main

import (
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"

	cli "github.com/jkearse3/dotfiles/packages/go-cli"
	realpath "github.com/jkearse3/dotfiles/packages/go-realpath"
)

// The coding profile can write the checkout and other runs' temp directories.
// Keep this profile independent of launcher settings and project overlays.
//
//go:embed profile.json
var profile []byte

// Nix sets the absolute executable. Go tests supply nono on PATH.
var nonoPath = "nono"

func main() {
	cli.Main(newCommand())
}

func newCommand() *cobra.Command {
	return &cobra.Command{
		Use:                   "run-isolated -- COMMAND [ARG...]",
		DisableFlagsInUseLine: true,
		Long: `Run one foreground command offline under nono, with a fresh working
directory, home and temporary directory. Its files are discarded on return.

COMMAND is found on the calling PATH or given by path. Its children inherit
absolute PATH entries in order, defaulting to /usr/bin:/bin if there are none.
Listing a directory grants no access to it.
The profile allows reads of the executable, system runtimes and the Nix store.
Git skips the host's system configuration.

Pass fixtures on stdin and collect results on stdout. Keep setup and cleanup
inside the command. Shell redirections in the caller are outside the sandbox.`,
		Args: func(cmd *cobra.Command, args []string) error {
			if cmd.ArgsLenAtDash() != 0 || len(args) == 0 || args[0] == "" {
				return errors.New("expected -- followed by a command")
			}

			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := restrictDescriptors(); err != nil {
				return err
			}

			program, err := exec.LookPath(args[0])
			if err != nil {
				return err
			}
			if !filepath.IsAbs(program) {
				cwd, err := realpath.Getwd()
				if err != nil {
					return err
				}
				// Preserve both link/.. and the executable's invocation name.
				program = cwd + "/" + program
			}

			parent := os.TempDir()
			if !filepath.IsAbs(parent) {
				return errors.New("TMPDIR must be absolute")
			}
			parent, err = filepath.EvalSymlinks(parent)
			if err != nil {
				return err
			}

			check := exec.Command(nonoPath)
			check.Stdin = cmd.InOrStdin()
			check.Stdout = cmd.OutOrStdout()
			check.Stderr = cmd.ErrOrStderr()
			check.Env = []string{"PATH=" + childPath(os.Getenv("PATH"))}

			err = runCheck(check, parent, program, args[1:])
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
					return cli.WithStatus(128+int(status.Signal()), err)
				}

				return cli.WithStatus(exit.ExitCode(), err)
			}

			return err
		},
	}
}

// Empty and relative entries would search the disposable working directory.
func childPath(path string) string {
	var dirs []string
	for _, dir := range filepath.SplitList(path) {
		if filepath.IsAbs(dir) {
			dirs = append(dirs, dir)
		}
	}
	if len(dirs) == 0 {
		return "/usr/bin:/bin"
	}

	return strings.Join(dirs, string(os.PathListSeparator))
}

// Sandbox path permissions cannot revoke a caller's open files or sockets.
// Keep just the three standard streams across exec.
func restrictDescriptors() error {
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		return err
	}

	for _, entry := range entries {
		fd, err := strconv.Atoi(entry.Name())
		if err != nil {
			return err
		}
		if fd > 2 {
			syscall.CloseOnExec(fd)
		}
	}

	return nil
}

// runCheck grants the command fresh directories only after setup succeeds.
// The outer directory stays outside the grants so a child cannot replace it.
func runCheck(check *exec.Cmd, parent, program string, args []string) (err error) {
	root, err := os.MkdirTemp(parent, "run-isolated.")
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, removeFixture(root))
	}()

	home := filepath.Join(root, "home")
	work := filepath.Join(root, "work")
	temp := filepath.Join(root, "tmp")
	control := filepath.Join(root, "control")
	for _, dir := range []string{home, work, temp, control} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
	}

	policy := filepath.Join(control, "profile.json")
	if err := os.WriteFile(policy, profile, 0o600); err != nil {
		return err
	}

	// nono protects its own state under HOME. Give it a separate home and
	// keep caller credentials, repository pointers and NONO_* overrides out.
	check.Dir = work
	check.Env = append(check.Env, "HOME="+control, "TMPDIR="+temp)
	// The profile grants directories relative to the work directory. Passing
	// them with --allow would split a single path at each comma.
	check.Args = append(check.Args, "wrap", "--silent", "--profile", policy,
		"--read-file", program, "--", program)
	check.Args = append(check.Args, args...)

	return check.Run()
}

// A permission test can leave populated read-only directories. On failure,
// restore traversal and removal rights on directories inside this run alone.
func removeFixture(path string) error {
	if err := os.RemoveAll(path); !errors.Is(err, fs.ErrPermission) {
		return err
	}

	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}

	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() || name == "." {
			return err
		}

		// Resolve the parent beneath root and never follow the final link,
		// even if the entry changed since the directory listing.
		parent, err := root.Open(filepath.Dir(name))
		if err != nil {
			return err
		}
		err = unix.Fchmodat(int(parent.Fd()), filepath.Base(name), 0o700, unix.AT_SYMLINK_NOFOLLOW)

		return errors.Join(err, parent.Close())
	})
	if err = errors.Join(err, root.Close()); err != nil {
		return err
	}

	return os.RemoveAll(path)
}
