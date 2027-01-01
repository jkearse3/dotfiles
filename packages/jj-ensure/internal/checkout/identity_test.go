package checkout_test

import (
	"strings"
	"testing"

	"github.com/jkearse3/dotfiles/packages/go-git/gittest"
	"github.com/jkearse3/dotfiles/packages/go-jj/jjtest"
	"github.com/jkearse3/dotfiles/packages/jj-ensure/internal/checkout"
)

// checkFailed checks that Ensure fails for dir, for the reason problem.
func checkFailed(t *testing.T, dir, problem string) {
	t.Helper()

	got, err := checkout.Ensure(dir, func(err error) { t.Errorf("warning: %v", err) })
	if err == nil || !strings.Contains(err.Error(), problem) {
		t.Errorf("got %q, %v; want %q", got, err, problem)
	}
}

// settings returns the configuration of the jj repository at root.
func settings(t *testing.T, root string) string {
	t.Helper()

	return jjtest.At(root).Run(t, "config", "list", "--repo", "--include-overridden")
}

const unsigned = `revsets.git-sign-on-push = "none()"
signing.backend = "none"
`

func TestIdentity(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	ensure(t, repo)
	const tess = "user.name = \"Tess\"\nuser.email = \"tess@example.com\"\n"
	checkSettings(t, repo, tess+unsigned)

	// A checkout that exists gets what changed, but its revisions keep their author.
	gittest.Run(t, repo, "config", "user.name", `Tess "T" Ter`)
	gittest.Run(t, repo, "config", "commit.gpgSign", "yes")
	gittest.Run(t, repo, "config", "gpg.format", "ssh")
	gittest.Run(t, repo, "config", "user.signingKey", "~/.ssh/key.pub")
	checkDescribed(t, repo, "compatible jj workspace at "+repo+"; would mirror jj commit identity tess@example.com (signing enabled)")
	ensure(t, repo)
	checkSettings(t, repo, `user.name = "Tess \"T\" Ter"
user.email = "tess@example.com"
revsets.git-sign-on-push = "~signed() & mine()"
signing.backend = "ssh"
signing.key = "~/.ssh/key.pub"
`)
	if author := author(t, repo); author != "Tess <tess@example.com>" {
		t.Errorf("the working copy is by %q", author)
	}

	// jj signs in no other way.
	gittest.Run(t, repo, "config", "gpg.format", "openpgp")
	ensure(t, repo)
	if got := settings(t, repo); !strings.Contains(got, unsigned[:strings.Index(unsigned, "\n")]) || !strings.Contains(got, `signing.backend = "none"`) {
		t.Errorf("with openpgp the settings are\n%s", got)
	}
}

// Without quotes, jj takes some of these for a value of another type, and refuses others.
func TestIdentityIsAlwaysText(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"true", "1984", `"Tess"`, `"T" Ter`, `[tess]`, "tess[bot]", `back\slash`, "Tëss & Co"} {
		repo := newRepo(t)
		gittest.Run(t, repo, "config", "user.name", name)
		ensure(t, repo)

		if author := author(t, repo); author != name+" <tess@example.com>" {
			t.Errorf("%s: the working copy is by %q", name, author)
		}
		checkDescribed(t, repo, "no changes: compatible jj workspace at "+repo)
	}
}

// checkSettings checks the lines of the configuration, in any order.
func checkSettings(t *testing.T, root, want string) {
	t.Helper()

	got := settings(t, root)
	for line := range strings.Lines(want) {
		if !strings.Contains(got, line) {
			t.Errorf("%q is missing in\n%s", line, got)
		}
	}
	if strings.Count(got, "\n") != strings.Count(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Git's configuration can depend on where the repository is, so a linked worktree gets
// that of the repository wherever it is itself.
func TestIdentityOfALinkedWorktree(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	linked := addWorktree(t, repo)
	ensure(t, linked)

	checkSettings(t, linked, "user.name = \"Tess\"\nuser.email = \"tess@example.com\"\n"+unsigned)
}

// Such as those of git -c, which Git also gives to an alias that runs jj-ensure.
func TestIdentityFromTheEnvironment(t *testing.T) {
	repo := newRepo(t)
	t.Setenv("GIT_CONFIG_PARAMETERS", "'user.email'='other@example.com'")

	ensure(t, repo)
	checkSettings(t, repo, "user.name = \"Tess\"\nuser.email = \"other@example.com\"\n"+unsigned)
}

func TestIncompleteIdentity(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	gittest.Run(t, repo, "config", "--unset", "user.email")
	ensure(t, repo)

	if got := settings(t, repo); got != "" {
		t.Errorf("got the settings\n%s", got)
	}
	checkDescribed(t, repo, "no changes: compatible jj workspace at "+repo)
}

func TestInvalidIdentity(t *testing.T) {
	t.Parallel()

	repo := newRepo(t)
	gittest.Run(t, repo, "config", "commit.gpgSign", "maybe")
	checkFailed(t, repo, "bad boolean config value 'maybe'")
}
