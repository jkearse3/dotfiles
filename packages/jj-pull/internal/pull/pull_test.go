package pull_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jj-pull/internal/pull"
	"github.com/jkearse3/dotfiles/packages/jj-pull/internal/terminal"
)

func TestMain(m *testing.M) {
	defer gittest.Isolate()()
	m.Run()
}

// clones are two of the same remote: of the user, who pulls, and of a teammate.
type clones struct {
	user, teammate jjtest.Checkout
}

func newClones(t *testing.T) clones {
	t.Helper()

	repo := jjtest.Init(t)

	return clones{
		user:     repo.Clone(t),
		teammate: repo.Clone(t),
	}
}

// commit has the user commit a change on parent.
func (c clones) commit(t *testing.T, message, parent string) {
	t.Helper()

	c.user.Run(t, "new", parent, "-m", message)
	write(t, c.user, message, message)
}

// amend has the user change a commit, and go on with another change.
func (c clones) amend(t *testing.T, message string) {
	t.Helper()

	c.user.Run(t, "edit", described(message))
	write(t, c.user, message, "amended")
	c.user.Run(t, "new")
}

func write(t *testing.T, repo jjtest.Checkout, name, content string) {
	t.Helper()

	if err := os.WriteFile(filepath.Join(repo.Path, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// track has the user fetch the bookmark, and follow it.
func (c clones) track(t *testing.T, bookmark string) {
	t.Helper()

	c.user.Run(t, "git", "fetch")
	c.user.Run(t, "bookmark", "track", bookmark, "--remote", "origin")
}

func described(message string) string {
	return `description(exact:"` + message + `\n")`
}

// pull pulls for the user, checks that the error has problem, or that there is none, and
// returns what is printed.
func (c clones) pull(t *testing.T, problem string) string {
	t.Helper()

	var output strings.Builder
	err := pull.Pull(c.user.Path, terminal.Streams{
		Out: &output,
		Err: &output,
	}, func(message string) { output.WriteString(message + "\n") })
	if (err == nil) != (problem == "") || err != nil && !strings.Contains(err.Error(), problem) {
		t.Fatalf("got %v; want %q\n%s", err, problem, output.String())
	}

	return output.String()
}

// checkParent checks what the user's commit with the message is on.
func (c clones) checkParent(t *testing.T, message, want string) {
	t.Helper()

	got := c.user.Run(t, "log", "--no-graph", "-r", described(message)+"-", "-T", "description.first_line()")
	if got != want {
		t.Errorf("%s is on %q; want %q", message, got, want)
	}
}

func TestWorkOnTrunkMovesOntoTheNewTrunk(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.commit(t, "mine", "main")
	c.commit(t, "more", "@")
	c.commit(t, "elsewhere", "root()")
	c.user.Run(t, "new", described("more"))
	c.teammate.Publish(t, "main", "theirs", "main")

	output := c.pull(t, "")
	if !strings.Contains(output, " onto trunk()\n") {
		t.Errorf("the destination is missing in:\n%s", output)
	}
	c.checkParent(t, "mine", "theirs")
	c.checkParent(t, "more", "mine")
	c.checkParent(t, "elsewhere", "") // It is not below the working copy.

	if output := c.pull(t, ""); strings.Contains(output, "Rebasing") {
		t.Errorf("a second pull rebases again:\n%s", output)
	}
}

func TestWorkOnABranchFollowsTheBranch(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.teammate.Publish(t, "feature", "one", "main")
	c.track(t, "feature")
	c.commit(t, "mine", "feature")

	c.teammate.Publish(t, "main", "theirs", "main")
	c.pull(t, "")
	c.checkParent(t, "mine", "one") // The branch is behind trunk(), and stays there.

	c.teammate.Publish(t, "feature", "two", "feature")
	c.pull(t, "")
	c.checkParent(t, "mine", "two")
}

// When trunk() has the base, the branch was merged.
func TestWorkOnAMergedBranchMovesOntoTrunk(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.teammate.Publish(t, "feature", "one", "main")
	c.track(t, "feature")
	c.commit(t, "mine", "feature")
	c.teammate.Publish(t, "main", "two", "feature")
	c.teammate.Run(t, "bookmark", "delete", "feature")
	c.teammate.Run(t, "git", "push", "--deleted")

	c.pull(t, "")
	c.checkParent(t, "mine", "two")
}

func TestARewrittenBranchStopsThePull(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.teammate.Publish(t, "feature", "one", "main")
	c.track(t, "feature")
	c.commit(t, "mine", "feature")
	c.teammate.Run(t, "abandon", "feature")
	c.teammate.Publish(t, "feature", "rewritten", "main")

	c.pull(t, "feature@origin no longer contains its base, which is not on trunk()")
	c.checkParent(t, "mine", "initial") // jj itself moves it off the commit that is gone.
}

func TestSeveralBranchesStopThePull(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.teammate.Publish(t, "shared", "shared", "main")
	c.teammate.Publish(t, "one", "one", "shared")
	c.teammate.Publish(t, "two", "two", "shared")
	c.teammate.Run(t, "bookmark", "delete", "shared")
	c.teammate.Run(t, "git", "push", "--deleted")
	c.track(t, "one")
	c.track(t, "two")
	c.commit(t, "mine", "one-")

	c.pull(t, "several branches contain its base at different tips (one@origin; two@origin)")
	c.checkParent(t, "mine", "shared")
}

// The older versions of its commits are on the remote, and it would end up on those.
func TestAmendedPushedWorkStays(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.commit(t, "mine", "main")
	c.user.Run(t, "bookmark", "create", "pr", "-r", "@")
	c.user.Run(t, "git", "push", "--bookmark", "pr")
	c.amend(t, "mine")
	c.teammate.Publish(t, "main", "theirs", "main")

	output := c.pull(t, "")
	if !strings.Contains(output, "rewrites pushed commits of pr@origin; leaving it in place") {
		t.Errorf("got:\n%s", output)
	}
	c.checkParent(t, "mine", "initial")

	c.teammate.Run(t, "git", "fetch")
	c.teammate.Run(t, "bookmark", "track", "pr", "--remote", "origin")
	c.teammate.Publish(t, "pr", "more", "pr")
	c.pull(t, "rewrites pushed commits of pr@origin, which changed on the remote since")
}

// Someone else can push the same commits, which the fetch then shows.
func TestWorkThatWasPushedMeanwhileStays(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.commit(t, "mine", "main")
	c.user.Run(t, "bookmark", "create", "feature", "-r", "@")
	c.user.Run(t, "new")
	before := c.user.CommitID(t, "feature")

	gittest.Run(t, c.teammate.Path, "fetch", "-q", c.user.Path, "feature:feature")
	c.teammate.Run(t, "git", "push", "--bookmark", "feature")
	c.teammate.Publish(t, "main", "theirs", "main")

	c.pull(t, "is now on a remote bookmark; not rebasing it")
	if after := c.user.CommitID(t, described("mine")); after != before {
		t.Errorf("the pushed commit is now %s; it was %s", after, before)
	}
}

// Two fetches at once can leave main@origin in two places, which the next one clears up.
func TestAConflictedRemoteBookmarkIsFetched(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.commit(t, "mine", "main")
	operation := c.user.Run(t, "operation", "log", "--no-graph", "--limit", "1", "-T", "id")
	c.teammate.Publish(t, "main", "first", "main")
	c.user.Run(t, "git", "fetch")
	c.teammate.Publish(t, "main", "second", "main-")
	c.user.Run(t, "git", "fetch", "--at-operation", operation)

	conflicted := c.user.Run(t, "bookmark", "list", "main", "--remote", "origin", "-T", `if(remote && conflict, name)`)
	if conflicted != "main" {
		t.Fatalf("main@origin is not conflicted: %q", conflicted)
	}

	c.pull(t, "")
	c.checkParent(t, "mine", "second")
}

// One stack without a place keeps the others where they are, too.
func TestNoStackMovesUnlessAllCan(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.teammate.Publish(t, "feature", "one", "main")
	c.track(t, "feature")
	c.commit(t, "fine", "main")
	c.commit(t, "stuck", "feature")
	c.user.Run(t, "new", described("fine"), described("stuck"))
	c.teammate.Run(t, "abandon", "feature")
	c.teammate.Publish(t, "feature", "rewritten", "main")
	c.teammate.Publish(t, "main", "theirs", "main")

	c.pull(t, "feature@origin no longer contains its base")
	c.checkParent(t, "fine", "initial")
}

func TestUnclearBasesFailBeforeTheFetch(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	c.teammate.Publish(t, "feature", "one", "main")
	c.track(t, "feature")
	c.user.Run(t, "new", "main", "feature", "-m", "merge")

	if output := c.pull(t, "is a merge of several bases; rebase it by hand"); output != "" {
		t.Errorf("jj printed:\n%s", output)
	}

	c.user.Run(t, "new", "main", "-m", "released")
	c.user.Run(t, "tag", "set", "v1", "-r", "@")
	c.user.Run(t, "new", "v1")
	if output := c.pull(t, "which is on neither trunk() nor a remote bookmark; rebase it by hand"); output != "" {
		t.Errorf("jj printed:\n%s", output)
	}
}

// trunk() can be on another remote than the default one.
func TestFetchesFromTheRemoteOfTrunk(t *testing.T) {
	t.Parallel()

	c := newClones(t)
	upstream := filepath.Join(t.TempDir(), "upstream")
	jjtest.At(filepath.Dir(upstream)).Run(t, "git", "init", upstream)
	source := jjtest.At(upstream)
	source.Run(t, "new", "root()", "-m", "first")
	source.Run(t, "bookmark", "create", "main", "-r", "@")
	source.Run(t, "new")
	path := strings.TrimSpace(source.Run(t, "git", "root"))
	c.user.Run(t, "git", "remote", "add", "upstream", path)
	c.user.Run(t, "git", "fetch", "--remote", "upstream")
	c.user.Run(t, "config", "set", "--repo", `revset-aliases."trunk()"`, "main@upstream")
	c.commit(t, "mine", "main@upstream")

	source.Run(t, "new", "main", "-m", "second")
	source.Run(t, "bookmark", "move", "main", "--to", "@")
	source.Run(t, "new")
	c.teammate.Publish(t, "main", "theirs", "main")

	c.pull(t, "")
	c.checkParent(t, "mine", "second")
	if known := c.user.Run(t, "log", "--no-graph", "-r", described("theirs")); known != "" {
		t.Errorf("it also fetches from origin:\n%s", known)
	}
}
