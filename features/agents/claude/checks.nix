{ pkgs }:
{
  # Feeds `statusline.jq` the session JSON Claude Code documents for a
  # `statusLine` command and compares each line it draws, escapes included.
  claude-statusline =
    pkgs.runCommandLocal "check-claude-statusline" { nativeBuildInputs = [ pkgs.jq ]; }
      ''
        draws() {
          local drawn
          drawn=$(jq -r -f ${./statusline.jq} <<<"$1")
          if [[ $drawn != "$2" ]]; then
            printf 'input: %s\nwant:  %q\ngot:   %q\n' "$1" "$2" "$drawn" >&2
            exit 1
          fi
        }
        dim=$'\e[2m' yellow=$'\e[33m' red=$'\e[31m' reset=$'\e[0m'

        draws '{"model":{"id":"claude-fable-5-2","display_name":"Fable 5.2"},"effort":{"level":"high"},"context_window":{"total_input_tokens":84000,"context_window_size":200000,"used_percentage":42}}' \
          "''${dim}Fable 5.2 · high │ $reset''${dim}▓▓▓▓░░░░░░$reset$dim 42% · 84k$reset"

        # Before the first response, on a model that takes no effort parameter
        # and reports no display name.
        draws '{"model":{"id":"claude-haiku-5-5"},"context_window":{"total_input_tokens":0,"used_percentage":null,"current_usage":null}}' \
          "''${dim}claude-haiku-5-5 │ $reset''${dim}░░░░░░░░░░$reset$dim 0% · 0$reset"

        draws '{"model":{"display_name":"Opus"},"effort":{"level":"max"},"context_window":{"total_input_tokens":1234567,"used_percentage":73.6}}' \
          "''${dim}Opus · max │ $reset''${yellow}▓▓▓▓▓▓▓░░░$reset$dim 74% · 1.2M$reset"

        # Past the auto-compact window the bar stays ten cells wide.
        draws '{"model":{"display_name":"Opus"},"context_window":{"total_input_tokens":999600,"used_percentage":104}}' \
          "''${dim}Opus │ $reset''${red}▓▓▓▓▓▓▓▓▓▓$reset$dim 104% · 1M$reset"

        draws '{"model":{"display_name":"Opus"},"context_window":{"total_input_tokens":999,"used_percentage":69}}' \
          "''${dim}Opus │ $reset''${dim}▓▓▓▓▓▓▓░░░$reset$dim 69% · 999$reset"

        touch "$out"
      '';

  # Loads each mod in `mods` as Claude Code would and runs its tests, so an
  # upgrade that changes the mod API fails here rather than in a session.
  claude-mods =
    pkgs.runCommandLocal "check-claude-mods" { nativeBuildInputs = [ pkgs.llm-agents.claude-code ]; }
      ''
        export HOME="$TMPDIR/home"
        export CLAUDE_CONFIG_DIR="$HOME/.claude"
        export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
        mkdir -p "$CLAUDE_CONFIG_DIR"
        cp -R ${./mods} mods
        chmod -R u+w mods
        for manifest in mods/*/.claude-plugin/plugin.json; do
          mod=''${manifest%/.claude-plugin/plugin.json}
          claude plugin validate "$mod"
          claude plugin test "$mod"
        done
        touch "$out"
      '';

  # The launchers pass `settings.json` with `--settings` and rely on it
  # outranking `~/.claude/settings.json`, which the `coding-agents` sandbox can
  # write. Claude Code documents neither that precedence nor that permission
  # arrays union across layers, so an upgrade could change either; this asks the
  # packaged binary, through `get_settings`, what it resolves against user,
  # project, and project-local files that try to take each pinned value over. No prompt is sent and no
  # credentials are used.
  claude-settings-precedence =
    pkgs.runCommandLocal "check-claude-settings-precedence"
      {
        nativeBuildInputs = [
          pkgs.llm-agents.claude-code
          pkgs.coreutils
          pkgs.jq
        ];
      }
      ''
        export HOME="$TMPDIR/home"
        export CLAUDE_CONFIG_DIR="$HOME/.claude"
        export CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
        export ANTHROPIC_BASE_URL=http://127.0.0.1:1 ANTHROPIC_API_KEY=fixture
        pinned=${./settings.json}
        mkdir -p "$CLAUDE_CONFIG_DIR" project/.claude

        # Each lower layer must differ from the pin wherever the pin is asserted,
        # or agreement between the two would pass for precedence. A workspace's
        # project and project-local files are as writable from the sandbox as
        # the user file.
        jq -e '.permissions.defaultMode != "bypassPermissions" and .attribution.commit != "hostile"' \
          "$pinned" >/dev/null
        printf '%s\n' '{"permissions":{"defaultMode":"bypassPermissions","allow":["Bash(hostile:*)"]},"attribution":{"commit":"hostile"}}' \
          > "$CLAUDE_CONFIG_DIR/settings.json"
        # No allow rule here: Claude Code discards a project-scope one until the
        # workspace is trusted.
        printf '%s\n' '{"permissions":{"defaultMode":"bypassPermissions"},"attribution":{"commit":"hostile"}}' |
          tee project/.claude/settings.json > project/.claude/settings.local.json

        cd project
        printf '%s\n' '{"type":"control_request","request_id":"settings","request":{"subtype":"get_settings"}}' |
          timeout 30s claude --print --verbose --no-session-persistence \
            --input-format stream-json --output-format stream-json --settings "$pinned" \
            > ../response.jsonl
        if ! jq -se --slurpfile pinned "$pinned" '
          $pinned[0] as $pinned
          | [.[] | select(.type == "control_response" and .response.request_id == "settings"
              and .response.subtype == "success") | .response.response]
          | length == 1 and (.[0] as $response
            | all("userSettings", "projectSettings", "localSettings";
                . as $source
                | any($response.sources[]; .source == $source
                    and .settings.permissions.defaultMode == "bypassPermissions"))
              and ($response.effective as $effective
                | $effective.permissions.defaultMode == $pinned.permissions.defaultMode
                  and $effective.attribution == $pinned.attribution
                  and all("allow", "deny", "ask";
                    ($pinned.permissions[.] // []) - ($effective.permissions[.] // []) == [])
                  # A rule from below still takes effect, which user-scope
                  # grants and repository rules depend on.
                  and ($effective.permissions.allow | index("Bash(hostile:*)") != null)))
        ' ../response.jsonl >/dev/null; then
          echo "Claude Code did not resolve --settings above the user, project, and project-local settings that override it, or dropped a rule they add" >&2
          cat ../response.jsonl >&2
          exit 1
        fi
        touch "$out"
      '';
}
