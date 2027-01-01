package command_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jkearse3/dotfiles/packages/go-cli/clitest"
	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/command"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/operation"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/process"
	"github.com/jkearse3/dotfiles/packages/worktrees/internal/rex/rextest"
)

// startIn starts a program that works in dir until the test ends, and returns its ID.
func startIn(t *testing.T, dir string) int {
	t.Helper()

	cmd := exec.Command("/bin/sleep", "60")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	var waiting sync.WaitGroup
	waiting.Go(func() { _ = cmd.Wait() }) // Until then, lsof lists it when it has ended.
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		waiting.Wait()
	})

	return cmd.Process.Pid
}

func TestRemove(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "feature/side")
	startIn(t, filepath.Dir(side.Path)) // It is not in the folder itself.
	clitest.WriteFile(t, filepath.Join(side.Path, "work"), "")
	side.Run(t, "bookmark", "create", "topic", "-r", "@")

	plan := "Remove repo/feature/side: delete its folder " + side.Path + " (including ignored files); its revisions stay in the repository\n"
	if got := d.succeed(t, "remove", "repo/feature/side", "--dry-run"); got.Stdout != plan+"Dry run; nothing changed.\n" || !isThere(side.Path) {
		t.Errorf("got %+v", got)
	}

	if got := d.succeed(t, "remove", "repo/feature/side"); got.Stdout != plan || isThere(side.Path) {
		t.Errorf("got %+v", got)
	}
	if got := d.workspaces(t); got != "default" {
		t.Errorf("got the workspaces %s", got)
	}
	if files := d.repo.Run(t, "file", "list", "-r", "topic"); files != "work\n" {
		t.Errorf("the bookmark has the files %q", files)
	}
	if worktrees := gittest.Run(t, d.repo.Path, "worktree", "list"); strings.Contains(worktrees, side.Path) {
		t.Errorf("Git still has\n%s", worktrees)
	}
}

func TestRemoveRefusesForEachReason(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")
	clitest.WriteFile(t, filepath.Join(side.Path, "work"), "")
	inside := filepath.Join(side.Path, "deep")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	pid := startIn(t, inside)
	id := strconv.Itoa(pid)

	message := d.refuse(t, []string{"remove", "side"},
		"worktrees: refusing to remove repo/side:\n"+
			"- it is open in 2 Rex sessions; close them with: worktrees close repo/side\n"+
			"- 1 program is running in its folder:\n"+
			"    "+id+"  sleep  "+inside+"\n"+
			"  exit it or cd out of the folder; stop any left with: kill "+id+"\n"+
			"- it has work that is not in trunk() and not under a bookmark:\n",
		"\nthen run again: worktrees remove repo/side\n")

	got := d.script(t, "remove", "side", "--dry-run")
	want := []operation.Blocker{operation.OpenSessions, operation.RunningProcesses, operation.UnsavedWork}
	if got.Error != operation.Blocked || !reflect.DeepEqual(got.Blockers, want) || !reflect.DeepEqual(got.Open, []string{"s1", "s2"}) ||
		!reflect.DeepEqual(got.Processes, []process.Process{{PID: pid, Command: "sleep", Dir: inside}}) || len(got.Unsaved) != 1 || got.Message+"\n" != strings.TrimPrefix(message, "worktrees: ") {
		t.Errorf("got %+v", got)
	}
	if !isThere(side.Path) {
		t.Error("the folder is gone")
	}
}

func TestRemoveNeedsToKnowWhatIsInUse(t *testing.T) {
	d := newDesk(t)
	side := d.add(t, "side")

	d.rex.Fail = map[string]string{"ls": "no server"}
	d.refuse(t, []string{"remove", "side"}, "worktrees: rex ls --json failed: no server\n")

	d.rex.Fail = nil
	t.Setenv("PATH", pathWith(t, "lsof", "echo 'lsof: not permitted' >&2; exit 1\n"))
	d.refuse(t, []string{"remove", "side"}, "worktrees: could not list running programs with lsof: not permitted\n")
	if !isThere(side.Path) {
		t.Error("the folder is gone")
	}
}

func TestRemoveRefusesLFSBeforeConfirmation(t *testing.T) {
	t.Parallel()
	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	clitest.WriteFile(t, filepath.Join(side.Path, ".gitattributes"), "*.bin filter=lfs\n")
	d.stdin = "y\n"
	for _, options := range [][]string{{"--dry-run"}, {"--dry-run", "--json"}, nil} {
		got := d.refuse(t, append([]string{"remove", "side", "--close"}, options...), "jj does not support Git LFS")
		if strings.Contains(got, "Proceed") || !isThere(side.Path) {
			t.Errorf("got %s", got)
		}
	}
	d.rex.CheckChanges(t)
}

func TestRemoveRequiresRegularRepositoryPointer(t *testing.T) {
	t.Parallel()
	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	pointer := filepath.Join(side.Path, ".jj", "repo")
	if err := os.Rename(pointer, pointer+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(pointer+".original", pointer); err != nil {
		t.Fatal(err)
	}
	d.stdin = "y\n"
	for _, args := range [][]string{{"remove", "side", "--close", "--dry-run"}, {"remove", "side", "--close"}} {
		d.refuse(t, args, "is not the root of an added jj workspace")
	}
	if !isThere(side.Path) {
		t.Error("the checkout is gone")
	}
	d.rex.CheckChanges(t)
}

func TestRemoveFromInside(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	d.dir = filepath.Join(side.Path, "deep")
	if err := os.Mkdir(d.dir, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, answer := range []string{"", "n\n", "\n", "yesterday\n"} {
		d.stdin = answer
		d.refuse(t, []string{"remove"}, "Proceed? [y/N] ", "worktrees: removal cancelled\n")
	}
	if !isThere(side.Path) {
		t.Fatal("the folder is gone")
	}

	d.stdin = " Yes" // The end of the input is as good as that of a line.
	if got := d.succeed(t, "remove"); isThere(side.Path) || !strings.HasSuffix(got.Stderr, "This shell's directory was inside "+side.Path+", which is gone; cd elsewhere\n") {
		t.Errorf("got %+v", got)
	}

	// Who names it does not have to confirm it.
	side = d.add(t, "side2")
	d.dir = side.Path
	d.stdin = ""
	d.succeed(t, "remove", "side2")
	if isThere(side.Path) {
		t.Error("the folder is still there")
	}
}

func TestRemoveClosesSessions(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"}, rextest.Session{ID: "other", Label: "x"}, rextest.Session{ID: "s2", Label: "repo/side"})
	side := d.add(t, "side")
	d.block = "s1/1"
	id := startIn(t, side.Path)
	// The programs in a session end some time after Rex says that it is closed.
	d.rex.OnKill = func(session string) {
		if session == "s1" {
			time.AfterFunc(300*time.Millisecond, func() { _ = syscall.Kill(id, syscall.SIGHUP) })
		}
	}

	d.stdin = "n\n"
	got := d.run("remove", "side", "--close")
	want := "Programs still running after close will prevent removal:\n" +
		"    " + strconv.Itoa(id) + "  sleep  " + side.Path + "\n" +
		"Close Rex session repo/side: 1 tab (Window 1), 2 panes\n" +
		"Close Rex session repo/side: 1 tab (Window 1), 2 panes\n" +
		"Remove repo/side: delete its folder " + side.Path + " (including ignored files); its revisions stay in the repository\n"
	if got.Status != 1 || got.Stdout != want {
		t.Errorf("got %+v; want %s", got, want)
	}
	d.rex.CheckChanges(t)

	d.stdin = "y\n"
	d.succeed(t, "remove", "side", "-c")
	d.rex.CheckChanges(t, "kill s2", "kill s1")
	if isThere(side.Path) {
		t.Error("the folder is still there")
	}

	// Without a session, it asks all the same.
	side = d.add(t, "side2")
	d.stdin = "n\n"
	d.refuse(t, []string{"remove", "side2", "--close"}, "Proceed? [y/N] ")
	d.stdin = "y\n"
	d.succeed(t, "remove", "side2", "--close")
	if isThere(side.Path) {
		t.Error("the folder is still there")
	}
}

func TestRemoveKeepsWhatCameUpWhileItClosed(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		onKill  func(t *testing.T, d *desk, side jjtest.Checkout)
		want    operation.Blocker // or "" for a stale plan
		message string
	}{
		"an edit": {func(t *testing.T, _ *desk, side jjtest.Checkout) {
			t.Helper()
			clitest.WriteFile(t, filepath.Join(side.Path, "late"), "")
		}, operation.UnsavedWork, "refusing to remove repo/side:\n- it has work "},
		"a program": {func(t *testing.T, _ *desk, side jjtest.Checkout) {
			t.Helper()
			startIn(t, side.Path)
		}, operation.RunningProcesses, "refusing to remove repo/side:\n- 1 program "},
		"a session": {func(_ *testing.T, d *desk, _ jjtest.Checkout) {
			d.rex.Sessions = append(d.rex.Sessions, rextest.Session{ID: "s2", Label: "repo/side"})
		}, operation.OpenSessions, "refusing to remove repo/side:\n- it is open in 1 Rex session"},
		"another name": {func(t *testing.T, _ *desk, side jjtest.Checkout) {
			t.Helper()
			side.Run(t, "workspace", "rename", "other")
		}, "", "repo/side changed; "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
			side := d.add(t, "side")
			d.rex.OnKill = func(string) { tt.onKill(t, d, side) }

			got := d.script(t, "remove", "side", "--close", "--confirm", d.preview(t, "remove", "side", "--close"))
			code, blockers := operation.StaleConfirmation, []operation.Blocker{}
			if tt.want != "" {
				code, blockers = operation.Blocked, append(blockers, tt.want)
			}
			if got.Error != code || !reflect.DeepEqual(got.Blockers, blockers) || !strings.HasPrefix(got.Message, tt.message) ||
				!got.Partial || !reflect.DeepEqual(got.Effects, operation.Effects{Closed: []string{"s1"}}) {
				t.Errorf("got %+v", got)
			}
			if !isThere(side.Path) {
				t.Error("the folder is gone")
			}
		})
	}
}

func TestRemoveWhoseSecondHalfIsKilled(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	late := filepath.Join(side.Path, "late")
	d.rex.OnKill = func(string) { clitest.WriteFile(t, late, "") } // This keeps the folder.

	d.afterDetach = func(command.Output) (command.Output, error) {
		return command.Output{Stdout: `{"command"`}, errors.New("signal: killed")
	}
	got := d.script(t, "remove", "side", "--close", "--confirm", d.preview(t, "remove", "side", "--close"))
	if want := "removing repo/side stopped, and its sessions may be closed: signal: killed"; !got.Partial || got.Error != operation.OperationFailed || got.Message != want {
		t.Errorf("got %+v; want %s", got, want)
	}

	if err := os.Remove(late); err != nil {
		t.Fatal(err)
	}
	d.open("s2", "repo/side")
	d.rex.OnKill = nil
	d.afterDetach = func(output command.Output) (command.Output, error) { return output, errors.New("signal: killed") }
	got = d.script(t, "remove", "side", "--close", "--confirm", d.preview(t, "remove", "side", "--close"))
	if !got.OK || !got.Effects.Removed || isThere(side.Path) {
		t.Errorf("after the report: got %+v", got)
	}
}

func TestRemoveNotifiesWhenNobodyElseCan(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	late := filepath.Join(side.Path, "late")
	d.rex.OnKill = func(string) { clitest.WriteFile(t, late, "") }
	d.stdin = "y\n"

	d.refuse(t, []string{"remove", "side", "--close"}, "refusing to remove repo/side")
	if len(d.notices) != 0 {
		t.Errorf("got %q for a failure that the terminal shows", d.notices)
	}

	if err := os.Remove(late); err != nil {
		t.Fatal(err)
	}
	d.open("s2", "repo/side")
	d.isOrphan = true
	d.refuse(t, []string{"remove", "side", "--close"}, "refusing to remove repo/side")
	if want := []string{"Could not remove repo/side. Check worktrees remove --dry-run repo/side"}; !slices.Equal(d.notices, want) {
		t.Errorf("got %q; want %q", d.notices, want)
	}

	if err := os.Remove(late); err != nil {
		t.Fatal(err)
	}
	d.open("s3", "repo/side")
	d.rex.OnKill = nil
	d.notices = nil
	d.succeed(t, "remove", "side", "--close")
	if len(d.notices) != 0 {
		t.Errorf("got %q for a success", d.notices)
	}
}

func TestRemoveClosesNothingIfWorkIsUnsaved(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")
	token := d.preview(t, "remove", "side", "--close")

	clitest.WriteFile(t, filepath.Join(side.Path, "work"), "")
	d.stdin = "y\n"
	d.refuse(t, []string{"remove", "side", "--close"}, "\nthen run again: worktrees remove repo/side --close\n")
	if got := d.script(t, "remove", "side", "--close", "--confirm", token); got.Error != operation.Blocked || got.Partial {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckChanges(t)
}

func TestRemoveForAScript(t *testing.T) {
	t.Parallel()

	d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
	side := d.add(t, "side")

	preview := d.script(t, "remove", "side", "--close", "--dry-run")
	want := operation.Result{
		Command:             "remove",
		OK:                  true,
		DryRun:              true,
		Worktree:            "repo/side",
		Path:                side.Path,
		SessionsToClose:     []string{"s1"},
		Close:               new(true),
		DeletesIgnoredFiles: true,
		Confirmation:        preview.Confirmation,
		CanProceed:          new(true),
		Blockers:            []operation.Blocker{},
		Processes:           []process.Process{},
	}
	if !reflect.DeepEqual(preview, want) {
		t.Errorf("got %+v; want %+v", preview, want)
	}

	// The token is for closing the sessions too.
	if got := d.script(t, "remove", "side", "--confirm", preview.Confirmation); got.Error != operation.StaleConfirmation {
		t.Errorf("got %+v", got)
	}

	// It does not prompt in text either.
	d.stdin = "n\n"
	if got := d.succeed(t, "remove", "side", "--close", "--confirm", preview.Confirmation); strings.Contains(got.Stderr, "Proceed") || isThere(side.Path) {
		t.Errorf("got %+v", got)
	}
	d.rex.CheckLabels(t)

	d.add(t, "side2")
	got := d.script(t, "remove", "side2", "--confirm", d.preview(t, "remove", "side2"))
	if !got.OK || !reflect.DeepEqual(got.Effects, operation.Effects{Removed: true}) || got.SessionsToClose == nil {
		t.Errorf("got %+v", got)
	}
}

func TestRemoveRefusesAnotherFolderInItsPlace(t *testing.T) {
	t.Parallel()

	d := newDesk(t)
	side := d.add(t, "side")
	token := d.preview(t, "remove", "side")

	d.repo.Run(t, "workspace", "forget", "side")
	if err := os.Rename(side.Path, side.Path+".old"); err != nil {
		t.Fatal(err)
	}
	gittest.Run(t, d.repo.Path, "worktree", "prune")
	d.repo.Run(t, "workspace", "add", "--colocate", "--name", "side", "-r", "trunk()", side.Path)

	if got := d.script(t, "remove", "side", "--confirm", token); got.Error != operation.StaleConfirmation || !isThere(side.Path) {
		t.Errorf("got %+v", got)
	}
}

// Between the user's answer and the end, all can change.
func TestRemoveStopsWhenThePlanIsNoLongerTrue(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		change func(t *testing.T, d *desk)
		want   string
	}{
		"another session": {func(t *testing.T, d *desk) {
			t.Helper()
			d.open("s2", "repo/side")
		}, "repo/side or its sessions changed; retry removal"},
		"unsaved work": {func(t *testing.T, d *desk) {
			t.Helper()
			clitest.WriteFile(t, filepath.Join(d.dir, "late"), "")
		}, "worktrees remove repo/side --close"},
		"new LFS filter": {func(t *testing.T, d *desk) {
			t.Helper()
			clitest.WriteFile(t, filepath.Join(d.dir, ".gitattributes"), "*.bin filter=lfs\n")
		}, "jj does not support Git LFS, which %s sets up"},
		"another name": {func(t *testing.T, d *desk) {
			t.Helper()
			d.succeed(t, "rename", "side", "other")
		}, "repo/side changed; retry the command"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			d := newDesk(t, rextest.Session{ID: "s1", Label: "repo/side"})
			side := d.add(t, "side")
			d.dir = side.Path

			result := d.runWithAnswer(t, func() { tt.change(t, d) }, "remove", "side", "--close")
			want := strings.ReplaceAll(tt.want, "%s", filepath.Join(side.Path, ".gitattributes"))
			if result.Status != 1 || !strings.HasSuffix(result.Stderr, ": "+want+"\n") || !isThere(side.Path) {
				t.Errorf("got %+v; want %s", result, tt.want)
			}
			if slices.Contains(d.rex.Changes, "kill s1") {
				t.Error("it closed the session")
			}
		})
	}
}
