# Draws Claude Code's status line from the session JSON it passes on stdin, for
# example `Fable 5.2 · high │ ▓▓▓▓░░░░░░ 42% · 84k`: the model, the session's
# reasoning effort, and how full the context is. Run with `jq -r`.

# A token count in short form: `840`, `84k`, `1.2M`.
def humanize:
  if . < 1000 then tostring
  elif . < 999500 then "\(. / 1000 | round)k"
  else "\(. / 100000 | round / 10)M"
  end;

# Ten cells, one per tenth of `$percent`, clamped to the bar's width.
def bar($percent):
  ([[($percent / 10 | round), 0] | max, 10] | min) as $filled
  | [range(10) | if . < $filled then "▓" else "░" end]
  | join("");

# The bar's SGR parameters: dim like the rest of the line until the context is
# worth a glance, then yellow, then red once compaction is close.
def tone($percent):
  if $percent >= 90 then "31" elif $percent >= 70 then "33" else "2" end;

# `used_percentage` is null until the session's first response. It measures
# `total_input_tokens` against the auto-compact window, which the input does not
# carry, so the line shows the count without a limit: `context_window_size` is
# the model's window and would disagree with the percentage.
(.context_window.used_percentage // 0) as $percent
| (.context_window.total_input_tokens // 0) as $tokens
# `effort` is absent for a model that takes no effort parameter.
| ([.model.display_name // .model.id // "?", .effort.level // empty] | join(" · ")) as $head
| "\u001b[2m\($head) │ \u001b[0m"
  + "\u001b[\(tone($percent))m\(bar($percent))\u001b[0m"
  + "\u001b[2m \($percent | round)% · \($tokens | humanize)\u001b[0m"
