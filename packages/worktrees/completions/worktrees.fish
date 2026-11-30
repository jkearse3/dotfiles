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
complete -c worktrees -n __fish_use_subcommand -a open -d "Show a worktree's session, creating it if needed"
complete -c worktrees -n __fish_use_subcommand -a list -d 'List every worktree with its state, where it is open, and its task'
complete -c worktrees -n __fish_use_subcommand -a reset -d 'Move a worktree without unsaved work onto a new change on trunk()'
complete -c worktrees -n __fish_use_subcommand -a close -d 'Close every session a worktree is open in'
complete -c worktrees -n __fish_use_subcommand -a remove -d "Delete a worktree's folder"

complete -c worktrees -n '__fish_seen_subcommand_from new' -l base -x -a '(__worktrees_revisions)' -d 'Revision to start on'

# Terminal apps worktrees supports, the values --app accepts.
complete -c worktrees -n '__fish_seen_subcommand_from open close' -l app -x -a rex -d 'Terminal app to act in'

complete -c worktrees -n '__worktrees_needs_worktree open' -a '(__worktrees_names)' -d Worktree

complete -c worktrees -n '__fish_seen_subcommand_from list; and not __fish_seen_argument -l names' -l json -d 'Print a JSON array'
complete -c worktrees -n '__fish_seen_subcommand_from list; and not __fish_seen_argument -l json' -l names -d 'Print only WORKTREE arguments'

complete -c worktrees -n '__worktrees_needs_worktree reset' -a '(__worktrees_names)' -d Worktree
complete -c worktrees -n '__fish_seen_subcommand_from reset' -l dry-run -d 'Say what reset would do'

complete -c worktrees -n '__worktrees_needs_worktree close' -a '(__worktrees_names)' -d Worktree
complete -c worktrees -n '__fish_seen_subcommand_from close' -l dry-run -d 'Say what close would close'

complete -c worktrees -n '__worktrees_needs_worktree remove' -a '(__worktrees_names)' -d Worktree
complete -c worktrees -n '__fish_seen_subcommand_from remove' -l dry-run -d 'Check what remove would delete'
