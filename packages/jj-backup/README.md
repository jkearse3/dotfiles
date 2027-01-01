# jj backup

Run `jj backup NAME [--remote REMOTE]` to fetch a bookmark and print the name of
its timestamped local backup. The remote defaults to origin. Remote-only
revisions get fresh change IDs so later rewrites leave the backup intact.
Backups are untracked and the jj configuration marks backup-* bookmarks private.

Use jjbb or jj-backup directly for shell completion. The jj alias passes
arguments through and honors -R via JJ_WORKSPACE_ROOT. Other global jj options
are not forwarded.
