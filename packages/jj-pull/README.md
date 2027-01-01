# jj pull

`jj-pull` fetches, then rebases the unpushed changes under `@` onto the newest
version of what they sit on, like `git pull --rebase`. Home Manager configures
`jj pull` as an alias for it.

- Changes on `trunk()` move onto the new `trunk()`.
- Changes on a pushed branch, such as a teammate's `feature@origin`, move onto
  that branch's new tip. A branch behind `trunk()` is not moved onto it; rebase
  it deliberately with `jj rebase`.
- Pushed commits are never rewritten.
- Changes that rewrite pushed commits, such as an amended commit of your own
  pull request, stay where they are.
- A fetch can move work off a removed commit. The helper names the affected
  bookmarks and skips its own rebase when:
  - the branch no longer contains the changes' base and the base is not on
    `trunk()`, such as after a force-push, a squash-merge, or a deletion without
    merging;
  - several branches contain the base at different tips, such as stacked pull
    requests;
  - changes rewrite pushed commits whose branch has since changed on the remote.

It fetches from the remotes of `trunk()` and of the bookmarks the changes follow
or rewrite, such as `upstream` when `trunk()` is `main@upstream`, or from jj's
default remotes when there are none. It takes no arguments and acts on the
workspace in `JJ_WORKSPACE_ROOT` when set, as `jj util exec` sets it, else the
repository in the current directory.
