# Neovim VCS inspection

## Installation and plugins

Home Manager installs every plugin and all tree-sitter grammars from
nixpkgs-unstable; `features/neovim/plugins.nix` lists them. They update with the
flake inputs through `nix run .#flake-update`, and Neovim never downloads
plugins or compiles parsers at runtime.

To add a plugin, add its `vimPlugins` attribute to `plugins.nix` under its
plugin name and add that name to the `plugins` list of the Lua spec that loads
it.

Home Manager installs `~/.config/nvim` as a read-only copy of `init.lua`,
`lua/`, and `after/`, so edits in a checkout reach Neovim only when you switch
from that checkout with `nix run .#switch-home`. From a secondary jj workspace
or linked Git worktree, the switch refuses unless you pass `--allow-worktree`.
Switching is also how to test a change.

To roll back a plugin update, restore the earlier `flake.lock` or `plugins.nix`
with jj and switch again. Do not activate an older Home Manager generation
instead: a generation from before this setup has no plugins in `site/pack/hm`,
but its `~/.config/nvim` still links to the checkout, so Neovim would run the
current Lua without its plugins.

## History and blame

- `<leader>glh`: repository history for the current file's repository (editor
  cwd for unnamed buffers). Enter opens a read-only commit patch; Ctrl-Y copies
  its SHA.
- `<leader>glf`: file history, following renames. Enter opens historical
  contents; Ctrl-S/Ctrl-V/Ctrl-T open them in a split, vertical split, or tab.
  Ctrl-D opens the full commit patch; Ctrl-Y copies the SHA.
- `<leader>gbf`: Gitsigns full-file blame; `<leader>gbl`: line blame.
- JJ comparisons use the shared file overview described below.

The fzf-lua commit, file-commit, and reflog pickers use read-only action
allowlists, including when called directly with `:FzfLua`. Other Git pickers,
existing stage/reset mappings, and LazyGit are unchanged and can still mutate
repositories.

## JJ inspection

All complete JJ comparisons use one retained, read-only **file overview**.
Opening it loads metadata only: every file starts collapsed, including a focused
file. There is no mandatory file-scope picker.

| Key          | Inspect                                                                                                                                               |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `<leader>jd` | Recorded working change. Refresh follows its change ID.                                                                                               |
| `<leader>jl` | Graph of JJ's configured log revisions; Enter reviews a revision against its parents.                                                                 |
| `<leader>jb` | Local bookmark range: nearest strictly older first-parent bookmark or trunk fork point → selected bookmark; Ctrl-L lists only that range's revisions. |
| `<leader>jf` | Rename-aware file history; Enter reviews the whole revision, focusing its historical filename.                                                        |
| `<leader>ja` | Recorded origin of the current line; focus its historical file header in the responsible revision.                                                    |
| `<leader>jr` | Resume the retained overview without refreshing or loading patches.                                                                                   |
| `<leader>jc` | Changes with review comments; Enter reviews one, Ctrl-X deletes its comments.                                                                         |
| `<leader>jx` | Cancel pending source lookup and outstanding review requests, including from a source-file buffer.                                                    |

`<leader>jb` shows descendants (`above`), bookmarks on `@` (`here`) and
ancestors (`below`) down the first-parent chain toward `trunk`. Remaining
bookmarks (`other`) follow alphabetically.

The cursor starts on a bookmark at `@` or the nearest bookmarked descendant,
falling back to the nearest bookmarked ancestor. Tied candidates stay together
in alphabetical order. Their labels stay highlighted as the cursor moves. Even a
single candidate opens in the picker for confirmation. Each name appears beside
its revision's first description line. Typing searches names only and moves the
cursor to the best match. Clearing the search moves it to the top row.

`<leader>jl` draws the graph from `jj log`. The cursor starts on `@`, or on its
first parent when `@` is empty, so Enter opens the revision being worked on. It
stops only on revisions, not on lines that join branches or mark elided gaps.
Typing moves it to the best match. Clearing the search moves it to the top row.

Rows show the subject or `(no description set)`, then `(empty)` and `(conflict)`
tags, then local bookmarks. Typing searches the text but not the graph, so
matches keep only their own piece of the drawing. The preview takes half the
height to leave room for the stack.

Use `:JjReview <id>` to review a revision against its parents without a bookmark
or a history search. A unique prefix works. With a change ID, `R` follows
rewrites. With a commit ID, it keeps that exact version. An invalid or ambiguous
ID leaves the current review intact.

The former `gdb` and `gdl` routes are now `jb` and `ja`. `gds` is removed: use
`jr` to return to review and buffer-local `f` to find a file. `gdr` and
standalone `je` are also absent. Git mappings remain separate; JJ failures never
silently switch comparison semantics to Git.

Revision and file-history pickers show metadata and changed files, not patches.
Both list at most 200 revisions; Enter opens the shared overview, Ctrl-E opens
previous drafts of the selected change, and Ctrl-Y copies its change ID. Unnamed
and non-file buffers are rejected for file/line inspection.

`jf` traces the recorded file backward through single-parent commits and
detected renames, including rename-plus-edit and repeated renames. Each row and
preview shows its historical filename; Enter selects that file's collapsed
header. Lookup is asynchronous, uses only metadata, and pins one operation.
`<leader>jx` cancels it; switching buffers discards late results. Unsaved
contents are not snapshotted; the path must exist in recorded `@`.

Rename detection is **inferred**, not definitive file identity. The header
always explains where tracing ended. Additions (including copies or undetected
renames), merges, and competing removed/renamed source paths stop traversal. A
delete/recreate does not join separate file lifetimes. Even unrelated
simultaneous deletions can make a rename too uncertain to follow. No merge
parent is silently selected.

Lookup skips unchanged commits, inspects at most 500 candidate commits, and
returns at most 200 matching revisions. A 30-second traversal budget is checked
between revisions; each individual request also has the existing 30-second
timeout and 2 MiB metadata cap. Budget-limited results are explicitly labeled
partial. Use Git `glf` if you need its alternative rename/history behavior. This
does not change `ja`'s annotation semantics or its existing 1 MiB analysis-patch
limit.

Bookmark ranges retain their existing first-parent policy—not a guessed default
branch or merge base. Missing ancestor bookmarks and ambiguous/conflicted
targets are errors. Multiple normal bookmark names at the same base are shown
together. The overview names the comparison and shows exact immutable
base/target IDs. Source resolution pins one JJ operation across its requests.

`ja` verifies disk and loaded buffer text against a pinned recorded `@` before
attributing a line. It validates surviving line shifts and refuses ambiguous or
copied/deleted mappings. It retains JJ's annotation semantics: JJ currently
stops at renames, so unchanged lines can be attributed to the rename itself
rather than their earlier origin. `jf`'s rename traversal does not override line
attribution. The file header is selected without expanding it: expand and page
to inspect the reported line. Saved-but-unrecorded edits, unsaved edits, and
stale buffers are refused.

### Within the overview

- **gS** saves one checkpoint per change or bookmark, replacing the previous
  one. **gu** switches between the full diff and changes since that checkpoint.
  **R** refreshes the current end. This compares the two target file trees, so
  changes inherited through a rebase are included. Mark files in the full diff.
- **gm** toggles a file review mark. **M** marks and advances to the next
  unreviewed file. A check mark survives reopening. A circular arrow means the
  compared file versions or modes changed.
- **Enter** opens the selected file. **-** returns to its overview entry. Use
  native folds for directories and hunks. The overview starts unfolded.
- The combined bookmark overview lists revision subjects in ancestry order,
  oldest first. Use **za** on Revisions to toggle the list (collapsed above 12
  revisions) or on a subject to read the description. **Enter** opens the
  revision against its parents. **gr** picks from the same pinned list anywhere
  in the range. **gR** returns to the combined view at the previous position.
  Selecting a revision from a checkpoint returns you to the full overview on
  **gR**. **R** on the combined view reloads the list. If the range metadata
  exceeds 2 MiB and the tip still fits, the file overview opens without the
  revision list.
- **`]f` / `[f`**, **`f`:** move between files in the current view.
- **`]c` / `[c`:** navigate hunks, continuing onto the next page or file.
- **`]p` / `[p`:** next/previous bounded patch page for the current file.
- **+ / _** increase or decrease file context by ten lines, starting at three.
- **gl** seeks a new source line across pages. Prefix the number with a minus
  sign to seek the old side. **gF** opens the verified file in a vertical split,
  **Ctrl-W gf** in a tab.
- **gf** maps a surviving source line from the comparison's target to recorded
  working-copy contents. Deleted lines have no target; unsafe disk/buffer
  mismatches are refused rather than jumping to misleading offsets.
- **`x`:** cancel pending source lookup and review requests.
- **`R`:** resolve the latest change or bookmark range, invalidate caches on
  success, and reload collapsed metadata. A failed source resolution retains the
  pinned view and completed caches. Historical drafts instead reload their exact
  commit.
- **`c`**, visual **`c`:** comment on the cursor line, or edit its comment; in
  visual mode, comment on the selected source lines of one file. The comment
  opens in a Markdown float. Use Ctrl-S to save and return, Ctrl-G to save and
  copy that point, or :q! to discard edits. Writing an empty comment deletes it.
  Use c on a file header for file feedback or gC for the whole review.
- **dc**, **]m / [m**, **C** delete, navigate or list comments.
- **gp** copies the current point. **gP** opens feedback selection. Drafts start
  selected unless stale. Space toggles a point, Enter copies, o opens, e edits
  and r resolves or reopens. Use **gs** after pasting to mark the last copied
  points submitted. Only unchanged points are marked.

Review comments are stored per repository and change ID under
`stdpath("data")/jj-review/comments`, so they survive restarts, amends, and
rebases. Each redraw re-anchors a comment to the nearest identical run of its
quoted lines: comments on a rewritten change are marked carried, and comments
whose lines are gone from a fully loaded file are marked stale. The batch picker
excludes them by default. Copying one explicitly with `gp` labels it outdated.
Unloaded quotes are marked unverified.

`<leader>jc` (`:JjReviewComments`) lists every change in the repository that has
review comments, marked open, landed (now immutable), gone (abandoned or
squashed away), or unreadable. `:JjReviewCommentsPrune` deletes the comments of
gone changes after confirmation; `:JjReviewCommentsPrune!` also deletes those of
landed changes. Comments on a squashed-away change are not moved to the change
that absorbed it. Unreadable stores are only deleted from the picker.

Reviews stay pinned until explicit refresh. The source-line gutter, syntax
highlighting, quickfix index, paging and navigation are shared across entry
points. Search covers the displayed page.

A file's patch renders whole when it fits in 10,000 patch lines / 2 MiB, with no
page footer; larger patches page at that size, with page numbers in the footer.
Generation is asynchronous and cancellable. Up to sixteen private file caches
are retained and only the focused file is rendered.

Each request times out after 30 seconds. File spools are capped at 32 MiB; file
overview at 4 MiB / 10,000 files, other metadata at 2 MiB; individual patch
lines at 2 MiB. Line-origin resolution analyzes only the selected file's origin
and forward comparison patches, with a **1 MiB limit on each file-scoped
analysis patch**. Unrelated repository changes do not consume that budget;
oversized selected-file patches are explicitly refused, never silently
truncated. File verification and working-copy jump mapping also have 1 MiB
limits. If line inspection exceeds these limits, use revision/bookmark review or
external tools instead. Failed patch generation never displays partial output.
Replacement, deletion, cancellation and editor exit clean up owned temporary
files.

### Previous drafts

Select a change in `jl` or `jf`, then **Ctrl-E**. This is draft history, not
commit ancestry: the selected revision and up to 199 predecessors are shown with
recording timestamps, exact commit IDs and descriptions.

- **Preview / Enter:** labeled changes from the draft's actual predecessor(s),
  with unrelated rebase-parent changes excluded by `jj evolog`. An initial draft
  has no earlier comparison. This interdiff remains a distinct read-only patch
  view.
- **Ctrl-D:** open the shared collapsed overview for that draft against its
  parents. Its refresh remains pinned to the exact draft, not the latest change
  version.
- **Ctrl-Y:** copy the stable change ID.

Inspection does not restore drafts, snapshot files, import Git refs, reconcile
divergent operation heads, or advance the operation log. Record edits and
resolve divergence through your normal JJ workflow first.

### Git-only alternatives

When JJ is unavailable or the repository is Git-only, use the existing explicit
Git routes: `glh` for repository history, `glf` for rename-following file
history, `gbl` for full line blame, and `gbf` for full-file blame. In the
Gitsigns blame buffer, `s` inspects the responsible commit. LazyGit (`gg`) and
existing mutation and gutter mappings are unchanged.

## Shareable links

`<leader>gy` copies a GitHub permalink for the current line, or the current
visual line range. `:CopyGitPermalink` also accepts an Ex line range.

Links use the full HEAD commit ID and URL-encoded repository-relative paths. The
helper requires a normal, named buffer whose contents and worktree file match
HEAD. Unsaved, staged, unstaged, untracked, and stale-buffer cases are rejected
rather than assigning misleading line numbers. Failure leaves the clipboard
unchanged.

Remote selection prefers the current branch's configured remote, then `origin`,
then a sole remote. Ambiguous remotes are rejected. HEAD must be reachable from
a local remote-tracking ref for that remote. This is an offline publication
check: it cannot detect stale tracking refs, remote deletion, or another
person's access permissions. Publish/fetch explicitly when necessary; the helper
never fetches.

Standard GitHub HTTPS and SSH URLs are supported. GitHub Enterprise hosts
require `vim.g.github_enterprise_urls = { "https://git.example.com" }`. SSH host
aliases and non-GitHub hosting providers are not inferred. Historical scratch
buffers are not permalink sources; select the corresponding working file
instead.

Fugitive commands (`:Git`, `:Gedit`, `:Gdiffsplit`, `:GBrowse`, etc.) and
Rhubarb's commit-message omnifunc are no longer installed.

See [tests/README.md](tests/README.md) for isolated regression-test commands.
