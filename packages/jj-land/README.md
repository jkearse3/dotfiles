# jj land

Use `jj land [REVSET] [--onto BOOKMARK] [--dry-run] [--forget]` to move the
local trunk bookmark to the configured advance target. Preview first with
`jj land --dry-run`. The target must follow the destination on a linear
first-parent stack. Landing deletes passed bookmarks, including those on the
target. Use --forget to keep a later push from deleting them remotely. Landing
never fetches or pushes.

Use jjbl or jj-land directly for completion. The jj alias honors -R through
JJ_WORKSPACE_ROOT. Other global jj options are not forwarded.
