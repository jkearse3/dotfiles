import { atom, memberOf, read, update } from "claude-code";
import type {
  EngineInterface,
  Register,
  SessionMessage,
  ThemeKey,
} from "claude-code";

// Folds every tool call in the terminal transcript to one clickable line that
// names the call and how it ended. A click opens that call alone (the engine's
// own row and its output under the line) and scrolls the view only as far as
// it takes to show the opened call whole, or its line at the top when the call
// is taller than the view; another click folds it again.
//
// The engine's `isExpanded` prop cannot tell the ctrl+o transcript from the
// normal view here, so it is ignored: with `verbose` on it is true on every
// row, and with `verbose` off the rows this mod unfolds out of a `ToolGroup`
// carry it as true too. `/tool-fold off` leaves every row as the engine draws
// it, ctrl+o included.

const isOpen = atom({ plugin: "tool-fold", key: "isOpen" } as const, false);
const isOff = atom({ plugin: "tool-fold", key: "isOff" } as const, false);

type ToolRow = {
  tool: string;
  input: unknown;
  isRunning: boolean;
  isErrored: boolean;
  isInterrupted: boolean;
  output?: unknown;
};

// Claude Code's own refusals, as 2.1.332 stores them in the call's result.
// Each is matched only at the start of the error, "Error: " prefix or not, so a
// tool's own message ("Permission denied", "... has been denied") stays an
// ordinary error.
//
// The person refusing stores a REJECTED wording: a decline with typed feedback
// at the permission dialog, any decline of a subagent's call, and possibly a
// main-conversation decline that Claude Code keeps on record behind a remote
// flag.
//
// In the main conversation, a plain "No" or Esc at the dialog, Esc dropping a
// queued call, and Esc or a new message while a call runs all store the same
// "User rejected tool use", and the engine flags each of those rows
// interrupted. Nothing a mod can read tells a refusal apart from a stop, so
// such a row reads as interrupted.
const REJECTED =
  /^(?:Error:\s*)?(?:The user doesn't want to (?:proceed with this tool use|take this action right now)|Permission for this tool use was denied\. The tool use was rejected)/;

// Claude Code's rules, modes and guards refusing, in exactly these 2.1.332
// wordings. Any other refusal (a hook's own reason, a wording not listed here,
// another version's) reads as an ordinary error showing its first line.
const DENIED = new RegExp(
  `^(?:Error:\\s*)?(?:${[
    // Settings deny rules on a tool, a read or an edit, don't ask mode, the
    // auto mode classifier, built-in safety checks, and calls that need an
    // approval nobody can give. A subagent's declined dialog opens like the
    // last of these, so REJECTED is tried first. What the "to use", "to read"
    // and "to edit" wordings name (a command, a path) may span lines.
    /Permission (?:to (?:use|read|edit) [\s\S]+? |for this (?:action|command|tool use) )(?:has been|was) denied/,
    // A deny rule on an agent type, such as `Agent(Plan)`.
    /Agent type '[^']+' has been denied by permission rule /,
    // A plugin's tool judge.
    /Permission to use \S+ denied by plugins? /,
    // A safety check or permission check that could not decide.
    /The server-side auto mode classifier gave no verdict/,
    /\S+ did not run\. The automatic safety check gave no verdict/,
    /\S+ was not run: its permission check could not be completed/,
    // A hook's denial or stop in Claude Code's words, not the hook's own.
    /Hook PreToolUse:\S+ denied this tool/,
    /Permission denied by hook/,
    /Execution stopped by PreToolUse hook/,
    // A path guard.
    /Access has been denied/,
  ]
    .map((wording) => wording.source)
    .join("|")})`,
);

// The fewest cells the tool's label keeps before the note gives way, and the
// fewest a note is cut to before it is dropped.
const MIN_LABEL_CELLS = 8;
const MIN_NOTE_CELLS = 3;

export const register: Register = (on) => {
  on("session.start", async ($, e, next) => {
    await $.command.register({
      name: "tool-fold",
      description:
        "Fold tool calls to one line each: on, off, or no argument to switch",
    });

    return next(e);
  });

  on("command.run", { command: "tool-fold" }, async ($, e) => {
    const wanted = e.args.trim().toLowerCase();

    if (wanted !== "" && wanted !== "on" && wanted !== "off") {
      return {
        text: "Usage: /tool-fold [on|off]. With no argument it switches.",
      };
    }

    const off = await update($, isOff, (value) =>
      wanted === "" ? !value : wanted === "off",
    );

    return {
      text: off
        ? "Tool calls are drawn as Claude Code draws them. /tool-fold on folds them again."
        : "Tool calls are folded to one line each. Click a line to open it.",
    };
  });

  // The engine folds runs of reads and searches into one count line; unfold
  // them so each call gets its own line like every other tool.
  on("ui.render", { component: "ToolGroup" }, async ($, e, next) => {
    if (
      e.surface !== "terminal" ||
      e.props.isExpanded ||
      (await read($, isOff))
    ) {
      return next(e);
    }

    return next({ ...e, props: { ...e.props, isExpanded: true } });
  });

  on("ui.render", { component: "ToolUse" }, async ($, e, next) => {
    if (e.surface !== "terminal" || (await read($, isOff))) {
      return next(e);
    }

    const row = memberOf(isOpen, e);
    const open = await read($, row);
    const { Box, Button, Text } = $.ui.resolve(e);
    const outcome = outcomeOf(e.props);
    // A Button lays its Text out itself and ignores `wrap`, so the line is
    // fitted here: the subject gives way first, then the label down to
    // MIN_LABEL_CELLS, then the note. The viewport is the conversation's
    // width; two cells are kept for its gutter.
    const width = (e.viewport?.columns ?? 100) - 2;
    const lead = cells(`⏵ ${outcome.mark} `);
    const noteRoom = width - lead - MIN_LABEL_CELLS - 2;
    const note =
      outcome.note && noteRoom >= MIN_NOTE_CELLS
        ? clip(outcome.note, noteRoom)
        : "";
    const tail = note ? cells(note) + 2 : 0;
    const label = clip(labelOf(e.props.tool), Math.max(1, width - lead - tail));
    const room = width - lead - cells(label) - tail - 1;
    const subject =
      room >= 4 ? clip(subjectOf(e.props.tool, e.props.input), room) : "";

    // Only the mark is styled; the rest of the line stays plain.
    const line = (
      <Button
        key={`tool-fold-${e.props.tool_use_id}`}
        plain
        onPress={async () => {
          const isOpening = await update($, row, (value) => !value);

          // The press is the person's own input, so the engine lets it move
          // the transcript; a refusal leaves the view where it is. `nearest`
          // moves the least that shows the opened call whole, and shows its
          // top when it is taller than the view.
          if (isOpening) {
            await $.ui.scroll({
              to: { requestId: e.requestId },
              block: "nearest",
            });
          }
        }}
      >
        <Text>{open ? "⏷ " : "⏵ "}</Text>
        <Text color={outcome.color}>{outcome.mark}</Text>
        <Text>{` ${label}`}</Text>
        <Text>{subject ? ` ${subject}` : ""}</Text>
        <Text>{note ? `  ${note}` : ""}</Text>
      </Button>
    );

    // A blank row above the first call after a prompt or a reply's text sets
    // each run of calls apart; calls inside a run stay packed.
    const isLive = e.props.output === undefined;
    const top = (await isRunStart($, e.props.tool_use_id, isLive)) ? 1 : 0;

    return (
      <Box flexDirection="column" marginTop={top}>
        {line}
        {open ? await next(e) : null}
      </Box>
    );
  });

  // A standalone row draws its output as a separate result block; hide it
  // with the row. Rows unfolded from a group draw their output inline.
  on("ui.render", { component: "ToolResult" }, async ($, e, next) => {
    if (e.surface !== "terminal" || (await read($, isOff))) {
      return next(e);
    }

    if (await read($, memberOf(isOpen, e))) {
      return next(e);
    }

    const { Box } = $.ui.resolve(e);

    return <Box />;
  });

  // A message drawn as the person's ends a run of calls, a delivered one too
  // (see `endRunAt`); the row itself is drawn as the engine draws it.
  on("ui.render", { component: "UserMessage" }, async ($, e, next) => {
    if (e.surface === "terminal" && !(await read($, isOff))) {
      await endRunAt($, e.requestId);
    }

    return next(e);
  });

  // A summary of the model's thinking is drawn as a reply's text (a bullet, a
  // faint ` · summary` after it), so it ends a run of calls as text does. The
  // history holds it as a row without text, like the thinking the terminal
  // hides, so only its drawing tells the two apart (see `endRunAt`).
  on("ui.render", { component: "AssistantMessage" }, async ($, e, next) => {
    if (
      e.surface === "terminal" &&
      e.props.isSummary &&
      !(await read($, isOff))
    ) {
      await endRunAt($, e.requestId);
    }

    return next(e);
  });
};

// How a folded tool line reports the way its call ended: its mark, the theme
// color of the mark (the only styled cell of the line), and the note itself
// when there is one.
type Outcome = { mark: string; color: ThemeKey; note?: string };

// Which calls start a run: the first call after a message drawn as the
// person's (a prompt, any other user message with text, or a delivered message
// such as a subagent's report, a task notification or another session's
// message), after text in a reply, or after a summary of the model's thinking.
// Read from the main conversation's history, which a resumed session already
// holds when its rows are first drawn. The first read takes its newest 4096
// rows, so an older call starts a run only as the first call after a message
// drawn as the person's or a summary (see `endRunAt`). Kept in the module, so
// a reload or a new process works it out again from the history.
const runs = {
  // The newest row read so far; reads after it return only what is new.
  anchor: undefined as string | undefined,
  // Whether the newest row read is text, or a delivered message came after it,
  // so the next call starts a run.
  isAfterText: false,
  // Per tool_use_id, whether the call starts a run, as the history decided it.
  starts: new Map<string, boolean>(),
  // Rows read with neither text, calls nor results (a summary's among them)
  // that nothing but more such rows has followed yet.
  bare: [] as string[],
  // Per such row followed by a call, that call: the one it starts a run of if
  // the row is drawn as a message (see `endRunAt`).
  callAfter: new Map<string, string>(),
  // The messages whose place among the runs is settled, by the requestId of
  // their UserMessage or summary row: a history row's uuid, or a delivered
  // message's.
  endedAt: new Set<string>(),
};

// Reads run one at a time, so rows drawn together never read the same history
// twice or claim the same text.
let queue: Promise<unknown> = Promise.resolve();

// A call the history holds answers from it. A live row (no output yet) is
// drawn just before its call joins the history, but after the text before it
// does, so the newest row read answers for it, provisionally: only the history
// read commits an answer, and the row is drawn again as its props change, at
// the latest when its call resolves. The rows of a viewed agent's transcript
// carry nothing that tells them from main's, so an agent's live call shows a
// gap while main's newest row is text or a delivered message, as does a second
// call main makes at once until it is drawn again after joining the history;
// main's calls never lose a gap. A resolved row the history reads never hold
// (another agent's, or one older than the newest 4096 rows the first read
// takes) gets no gap, unless it is the first call after a message drawn as the
// person's (see `endRunAt`).
async function isRunStart(
  $: EngineInterface,
  id: string,
  isLive: boolean,
): Promise<boolean> {
  const known = runs.starts.get(id);

  if (known !== undefined) {
    return known;
  }

  const decided = queue.then(() => decideRunStart($, id, isLive));
  queue = decided.catch(() => undefined);

  return decided;
}

async function decideRunStart(
  $: EngineInterface,
  id: string,
  isLive: boolean,
): Promise<boolean> {
  if (!runs.starts.has(id)) {
    await readNewRows($);
  }

  const known = runs.starts.get(id);

  if (known !== undefined || !isLive) {
    return known ?? false;
  }

  return runs.isAfterText;
}

// Settles where the message row `requestId` (a UserMessage, or an
// AssistantMessage summary) ends a run. A text row among the history rows read,
// such as a recent prompt, already ended its run there, and a row read without
// text names the call after it, so a resumed session does not read the rest of
// its history once per message. Any other row, such as a delivered message
// stored as an attachment (a subagent's report is), which the history leaves
// out, or a message older than the newest 4096 rows, anchors a read of the rows
// after it. Either way the first call after it starts a run, and while nothing
// has followed it, the next call does. A resumed session draws its calls before
// its messages, so a call already drawn without its gap is drawn again.
function endRunAt($: EngineInterface, requestId: string): Promise<void> {
  if (runs.endedAt.has(requestId)) {
    return Promise.resolve();
  }

  const ended = queue.then(() => placeRunEnd($, requestId));
  queue = ended.catch(() => undefined);

  return ended;
}

async function placeRunEnd(
  $: EngineInterface,
  requestId: string,
): Promise<void> {
  // The rows read first may settle the message itself.
  await readNewRows($);

  if (runs.endedAt.has(requestId)) {
    return;
  }

  const call = runs.callAfter.get(requestId);

  if (call !== undefined) {
    runs.endedAt.add(requestId);
    startRunAt($, call);
    return;
  }

  if (runs.bare.includes(requestId)) {
    runs.endedAt.add(requestId);
    runs.isAfterText = true;
    return;
  }

  // A prompt's row is first drawn under an id that anchors nowhere, then
  // under its stored row's; only the second settles anything.
  const after = await $.session.messages({ after: requestId });

  if ("deny" in after) {
    return;
  }

  runs.endedAt.add(requestId);

  const next = after.find((row) => isTextRow(row) || row.toolUses.length > 0);

  if (next === undefined) {
    runs.isAfterText = true;
    return;
  }

  // Text after the message starts the run itself.
  const first = next.toolUses[0];

  if (isTextRow(next) || first === undefined) {
    return;
  }

  startRunAt($, first.tool_use_id);
}

// Makes the call `id` start a run. A call drawn before this was drawn without
// its gap, whether the history decided it or never held it, so it is drawn
// again.
function startRunAt($: EngineInterface, id: string): void {
  const wasStart = runs.starts.get(id);
  runs.starts.set(id, true);

  if (wasStart !== true) {
    $.ui.invalidate("ui.render");
  }
}

// Reads the rows after the anchor. When the anchor is gone (a /clear, a
// compaction, another session resumed in place), starts over from the newest
// rows the history holds.
async function readNewRows($: EngineInterface): Promise<void> {
  for (;;) {
    let rows =
      runs.anchor === undefined
        ? await $.session.messages({ last: 4096 })
        : await $.session.messages({ after: runs.anchor });

    if ("deny" in rows) {
      runs.anchor = undefined;
      runs.isAfterText = false;
      runs.bare = [];
      rows = await $.session.messages({ last: 4096 });

      if ("deny" in rows) {
        return;
      }
    }

    for (const row of rows) {
      // A message's own row settles where it ends a run (see `endRunAt`), and
      // so does text after a row without it: the text starts the run.
      if (isTextRow(row)) {
        runs.isAfterText = true;

        for (const uuid of [...runs.bare, row.uuid]) {
          if (uuid !== undefined) {
            runs.endedAt.add(uuid);
          }
        }

        runs.bare = [];
      } else if (
        row.toolUses.length === 0 &&
        !row.toolResults?.length &&
        row.uuid !== undefined
      ) {
        runs.bare.push(row.uuid);
      }

      const first = row.toolUses[0];

      if (first !== undefined) {
        for (const uuid of runs.bare) {
          runs.callAfter.set(uuid, first.tool_use_id);
        }

        runs.bare = [];
      }

      for (const use of row.toolUses) {
        if (!runs.starts.has(use.tool_use_id)) {
          runs.starts.set(use.tool_use_id, runs.isAfterText);
        }

        runs.isAfterText = false;
      }

      runs.anchor = row.uuid ?? runs.anchor;
    }

    // A read returns 4096 rows at most; read on when it was full.
    if (rows.length < 4096) {
      return;
    }
  }
}

// Whether a history row is a message's text, not a tool result's.
function isTextRow(row: SessionMessage): boolean {
  return row.text !== "" && !row.toolResults?.length;
}

function outcomeOf(row: ToolRow): Outcome {
  if (row.isRunning) {
    return { mark: "⋯", color: "suggestion", note: "running" };
  }

  if (row.isInterrupted) {
    return { mark: "⊘", color: "warning", note: "interrupted" };
  }

  if (row.isErrored) {
    const error = linesOf(row.output).join("\n");

    if (REJECTED.test(error)) {
      return { mark: "⊗", color: "permission", note: "rejected" };
    }

    if (DENIED.test(error)) {
      return { mark: "⊗", color: "permission", note: "denied" };
    }

    const text = errorOf(row.output);

    return { mark: "✗", color: "error", note: clip(text || "error", 60) };
  }

  // Neither running nor resolved: its input still streaming, queued behind
  // another call, awaiting the permission dialog, or never answered.
  if (row.output === undefined) {
    return { mark: "○", color: "inactive", note: "waiting" };
  }

  return { mark: "✓", color: "success" };
}

// `mcp__server__tool` reads as `server:tool`; every other name as given.
function labelOf(tool: string): string {
  const mcp = /^mcp__(.+?)__(.+)$/.exec(tool);

  return mcp ? `${mcp[1]}:${mcp[2]}` : tool;
}

// The one input field that says what the call was about, as its first line.
function subjectOf(tool: string, input: unknown): string {
  if (typeof input !== "object" || input === null) {
    return "";
  }

  const fields = input as Record<string, unknown>;
  const text = (key: string) =>
    typeof fields[key] === "string" ? firstLine(fields[key]) : "";

  switch (tool) {
    case "Bash":
      return text("command");
    case "Read":
    case "Write":
    case "Edit":
    case "NotebookEdit":
      return shortPath(text("file_path") || text("notebook_path"));
    case "Grep":
    case "Glob":
      return [text("pattern"), shortPath(text("path"))]
        .filter(Boolean)
        .join("  in ");
    case "Agent":
    case "Task":
      return text("description");
    case "WebFetch":
      return text("url");
    case "WebSearch":
      return text("query");
    case "Skill":
      return text("skill");
    case "TodoWrite":
      return Array.isArray(fields.todos) ? `${fields.todos.length} todos` : "";
  }

  const first = Object.values(fields).find(
    (value) => typeof value === "string",
  );

  return typeof first === "string" ? firstLine(first) : "";
}

// The last three segments of a path, so the file name always shows.
function shortPath(path: string): string {
  const parts = path.split("/").filter(Boolean);

  return parts.length > 3 ? `…/${parts.slice(-3).join("/")}` : path;
}

// The first line of `value` that is not blank, as plain text (see `linesOf`).
function firstLine(value: unknown): string {
  return linesOf(value)[0] ?? "";
}

// A failed command's error reads `Exit code N` and then its stderr: show both.
function errorOf(value: unknown): string {
  const [first = "", second] = linesOf(value);
  const exit = /^(?:Error:\s*)?Exit code (\d+)$/.exec(first);

  if (!exit) {
    return first;
  }

  return second ? `exit ${exit[1]}: ${second}` : `exit ${exit[1]}`;
}

// The lines of a tool's text output or error that are not blank, trimmed and
// reduced to plain text by `plainOf`.
function linesOf(value: unknown): string[] {
  const fields =
    typeof value === "object" && value !== null
      ? (value as Record<string, unknown>)
      : {};
  const text =
    typeof value === "string"
      ? value
      : String(fields.error ?? fields.stderr ?? "");

  return plainOf(text.replace(/<\/?tool_use_error>/g, ""))
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
}

// `text` with only characters the line can show and `cellsOf` measures, line
// breaks kept. Tool output and input carry color codes and other escape
// sequences, which are dropped; any other control character, tab and carriage
// return included, becomes a space; and a lone surrogate or U+10EEEE becomes
// U+FFFD. Claude Code refuses a Button or Text holding a control character, a
// lone surrogate or U+10EEEE and draws its own row instead, and the terminal
// widens a tab to the next multiple of eight cells.
function plainOf(text: string): string {
  return text
    .replace(
      /\u001b(?:\[[0-?]*[ -/]*[@-~]|\][^\u0007\u001b]*(?:\u0007|\u001b\\)|[@-Z\\-_])/g,
      "",
    )
    .replace(/[\u0000-\u0009\u000b-\u001f\u007f-\u009f]/g, " ")
    .replace(/\p{Cs}|\u{10EEEE}/gu, "\uFFFD");
}

// Cuts `text` to at most `max` terminal cells, ending in "…" when cut.
function clip(text: string, max: number): string {
  if (cells(text) <= max) {
    return text;
  }

  let kept = "";
  let used = 0;

  for (const char of text) {
    const width = cellsOf(char);

    if (used + width > max - 1) {
      break;
    }

    kept += char;
    used += width;
  }

  return `${kept}…`;
}

function cells(text: string): number {
  let total = 0;

  for (const char of text) {
    total += cellsOf(char);
  }

  return total;
}

// Terminal cells one code point takes: two for East Asian wide and fullwidth
// characters and emoji, none for combining marks and zero-width spaces.
function cellsOf(char: string): number {
  const code = char.codePointAt(0) ?? 0;

  if (
    (code >= 0x0300 && code <= 0x036f) ||
    (code >= 0x200b && code <= 0x200f) ||
    (code >= 0xfe00 && code <= 0xfe0f)
  ) {
    return 0;
  }

  const isWide =
    (code >= 0x1100 && code <= 0x115f) ||
    (code >= 0x2e80 && code <= 0xa4cf) ||
    (code >= 0xac00 && code <= 0xd7a3) ||
    (code >= 0xf900 && code <= 0xfaff) ||
    (code >= 0xfe30 && code <= 0xfe4f) ||
    (code >= 0xff00 && code <= 0xff60) ||
    (code >= 0xffe0 && code <= 0xffe6) ||
    (code >= 0x1f300 && code <= 0x1faff) ||
    (code >= 0x20000 && code <= 0x3fffd);

  return isWide ? 2 : 1;
}
