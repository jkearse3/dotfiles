function __worktrees_command
    # Whether the command being completed is one of $argv; unlike
    # __fish_seen_subcommand_from, `repo list` and `repo remove` are not list and remove.
    set -l tokens (commandline -opc)
    test (count $tokens) -ge 2; and contains -- $tokens[2] $argv
end

function __worktrees_needs_worktree
    set -l command $argv[1]
    set -l tokens (commandline -opc)
    test (count $tokens) -ge 2; and test $tokens[2] = $command; or return 1
    # The token after a bare --app is its value, not the WORKTREE.
    set -l is_app_value false
    for token in $tokens[3..-1]
        if test $is_app_value = true
            set is_app_value false
            continue
        end
        switch $token
            case --app
                set is_app_value true
            case '-*'
            case '*'
                return 1
        end
    end
    return 0
end

function __worktrees_needs_repo_command
    set -l tokens (commandline -opc)
    test (count $tokens) -eq 2; and test $tokens[2] = repo
end

function __worktrees_repo_command
    # Whether the command being completed is `repo` followed by one of $argv.
    set -l tokens (commandline -opc)
    test (count $tokens) -ge 3; and test $tokens[2] = repo; and contains -- $tokens[3] $argv
end

function __worktrees_needs_repo_path
    # Whether `repo $argv[1]` is waiting for its PATH, REPOSITORY, or OLD.
    set -l tokens (commandline -opc)
    test (count $tokens) -ge 3; and test $tokens[2] = repo; and test $tokens[3] = $argv[1]; or return 1
    # The token after a bare --name is its value, not the PATH.
    set -l is_name_value false
    for token in $tokens[4..-1]
        if test $is_name_value = true
            set is_name_value false
            continue
        end
        switch $token
            case --name
                set is_name_value true
            case '-*'
            case '*'
                return 1
        end
    end
    return 0
end

function __worktrees_names
    worktrees list --names 2>/dev/null
end

function __worktrees_revisions
    printf '%s\t%s\n' 'trunk()' 'Trunk' '@' 'Current revision' '@-' 'Parent revision'
    jj bookmark list --ignore-working-copy -T 'if(!remote && present, name ++ "\n")' 2>/dev/null
end

complete -c worktrees -f
complete -c worktrees -s h -l help -d 'Show help'
complete -c worktrees -n __fish_use_subcommand -a new -d 'Create a worktree in the current repository'
complete -c worktrees -n __fish_use_subcommand -a open -d "Show a worktree's session or space, creating it if needed"
complete -c worktrees -n __fish_use_subcommand -a rename -d 'Rename a worktree and its sessions and spaces'
complete -c worktrees -n __fish_use_subcommand -a list -d "List the registered repositories' worktrees"
complete -c worktrees -n __fish_use_subcommand -a reset -d 'Move a worktree without unsaved work onto a new change on trunk()'
complete -c worktrees -n __fish_use_subcommand -a close -d 'Close every session or space a worktree is open in'
complete -c worktrees -n __fish_use_subcommand -a remove -d "Delete a worktree's folder"
complete -c worktrees -n __fish_use_subcommand -a repo -d 'Register, rename, unregister, list, or migrate repositories'

complete -c worktrees -n '__worktrees_command new' -l base -x -a '(__worktrees_revisions)' -d 'Revision to start on'

# Terminal apps worktrees supports, the values --app accepts.
complete -c worktrees -n '__worktrees_command open close' -l app -x -a 'rex herdr' -d 'Terminal app to act in'

complete -c worktrees -n '__worktrees_needs_worktree open' -a '(__worktrees_names)' -d Worktree

# Only OLD completes; NEW is a name of the user's choosing.
complete -c worktrees -n '__worktrees_needs_worktree rename' -a '(__worktrees_names)' -d Worktree

complete -c worktrees -n '__worktrees_command list; and not __fish_seen_argument -l names' -l json -d 'Print a JSON array'
complete -c worktrees -n '__worktrees_command list; and not __fish_seen_argument -l json' -l names -d 'Print only WORKTREE arguments'

complete -c worktrees -n '__worktrees_needs_worktree reset' -a '(__worktrees_names)' -d Worktree
complete -c worktrees -n '__worktrees_command reset' -l dry-run -d 'Say what reset would do'

complete -c worktrees -n '__worktrees_needs_worktree close' -a '(__worktrees_names)' -d Worktree
complete -c worktrees -n '__worktrees_command close' -l dry-run -d 'Say what close would close'

complete -c worktrees -n '__worktrees_needs_worktree remove' -a '(__worktrees_names)' -d Worktree
complete -c worktrees -n '__worktrees_command remove' -l dry-run -d 'Check what remove would delete'

complete -c worktrees -n __worktrees_needs_repo_command -a add -d 'Register a repository'
complete -c worktrees -n __worktrees_needs_repo_command -a rename -d "Rename a repository and relabel its worktrees' sessions and spaces"
complete -c worktrees -n __worktrees_needs_repo_command -a remove -d 'Unregister a repository'
complete -c worktrees -n __worktrees_needs_repo_command -a list -d 'Print the registered repositories'
complete -c worktrees -n __worktrees_needs_repo_command -a migrate -d 'Convert the old registry and relabel sessions and spaces'
complete -c worktrees -n '__worktrees_needs_repo_path add' -x -a '(__fish_complete_directories)'
# NAME is a name of the user's choosing.
complete -c worktrees -n '__worktrees_repo_command add' -l name -x -d 'Name to register it under'
# Only OLD completes; NEW is a name of the user's choosing.
complete -c worktrees -n '__worktrees_needs_repo_path rename' -x -a '(worktrees repo list --names 2>/dev/null)' -d Repository
complete -c worktrees -n '__worktrees_needs_repo_path remove' -x -a '(worktrees repo list --names 2>/dev/null)' -d Repository
complete -c worktrees -n '__worktrees_repo_command list' -l names -d 'Print only the names'
complete -c worktrees -n '__worktrees_repo_command migrate' -l dry-run -d 'Say what migrate would do'
