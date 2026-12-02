import { expect, test } from "claude-code/testing";
import type { Mounted, TestBody } from "claude-code/testing";

const ROW = {
  plugin: "tool-fold",
  component: "ToolUse",
  requestId: "call-1",
  surface: "terminal",
  props: {
    tool_use_id: "call-1",
    tool: "Bash",
    input: { command: "git push origin main\necho done" },
    isRunning: false,
    isErrored: true,
    isInterrupted: false,
    isExpanded: true,
    output: "<tool_use_error>Error: remote rejected</tool_use_error>",
  },
} as const;

// `/tool-fold` as the person types it; each test adds the `args`.
const COMMAND = {
  command: "tool-fold",
  origin: { kind: "composer" },
  presentation: { isFullscreen: false, columns: 100 },
} as const;

const RESULT = {
  plugin: "tool-fold",
  component: "ToolResult",
  requestId: "call-1",
  surface: "terminal",
  props: {
    tool_use_id: "call-1",
    tool: "Bash",
    output: {},
    isErrored: true,
    isExpanded: true,
  },
} as const;

// One row of the main conversation's history: a user or assistant message's
// text, the calls it makes, or the results it carries.
type HistoryRow = {
  role: "user" | "assistant";
  text?: string;
  calls?: string[];
  results?: string[];
};

// Stands for the session's history as `$.session.messages` reads it, `last`
// and `after` included; an `after` row that is gone is refused. Rows pushed to
// `rows` later show up in later reads. Each of `anchors` is a row the history
// leaves out but reads on from, as Claude Code does a delivered message's
// attachment row: its uuid, and how many rows of `rows` are ahead of it. Each
// read's `after` is pushed to `afterReads`. `newest` caps the rows a `last`
// read returns, standing for a history longer than the 4096 rows it takes.
function history(
  on: Parameters<TestBody>[1],
  rows: HistoryRow[] = [],
  {
    anchors = {},
    afterReads = [],
    newest = Infinity,
  }: {
    anchors?: Record<string, number>;
    afterReads?: string[];
    newest?: number;
  } = {},
) {
  on("session.messages", (_, e) => {
    const all = rows.map((row, index) => ({
      role: row.role,
      text: row.text ?? "",
      toolUses: (row.calls ?? []).map((id) => ({
        tool_use_id: id,
        tool: "Bash",
        input: {},
      })),
      toolResults: (row.results ?? []).map((id) => ({
        tool_use_id: id,
        text: "",
        isError: false,
      })),
      uuid: `row-${index}`,
    }));

    if (e.after !== undefined) {
      afterReads.push(e.after);

      const at = all.findIndex((row) => row.uuid === e.after);
      const ahead = anchors[e.after] ?? (at < 0 ? undefined : at + 1);

      return {
        value:
          ahead === undefined
            ? { deny: `${e.after} is gone` }
            : all.slice(ahead),
      };
    }

    return { value: all.slice(-Math.min(e.last ?? 4096, newest)) };
  });

  return rows;
}

test("a failed call folds to one line that names the error, and a press opens it and scrolls to it", async ($, on) => {
  history(on);
  // Stands for the engine's own row and result.
  on("ui.render", ($, e) => {
    const { Text } = $.ui.resolve(e);

    return <Text>engine {e.component}</Text>;
  });

  const row = await $.ui.mount(ROW);
  const result = await $.ui.mount(RESULT);
  const otherRow = await $.ui.mount({
    ...ROW,
    requestId: "call-other",
    props: { ...ROW.props, tool_use_id: "call-other" },
  });
  const otherResult = await $.ui.mount({
    ...RESULT,
    requestId: "call-other",
    props: { ...RESULT.props, tool_use_id: "call-other" },
  });

  expect(
    await row.find({ type: "Text", text: /git push origin main/ }),
  ).toBeDefined();
  expect(
    await row.find({ type: "Text", text: /Error: remote rejected/ }),
  ).toBeDefined();
  expect(await row.find({ type: "Text", text: /echo done/ })).toBeUndefined();
  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeUndefined();
  expect(
    await result.find({ type: "Text", text: /engine ToolResult/ }),
  ).toBeUndefined();

  // The kit (2.1.332) has no `$.ui.scroll` for a plugin's call from a press,
  // and no hook of the test's sees that call, so it shows only as the press
  // failing with the kit's error naming it: opening scrolls, closing does not.
  const failureOf = (press: Promise<unknown>) =>
    press.then(
      () => "",
      (error: unknown) => String(error),
    );

  expect(await failureOf(row.press({ key: "tool-fold-call-1" }))).toMatch(
    /no implementation for ui\.scroll/,
  );
  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeDefined();
  expect(
    await result.find({ type: "Text", text: /engine ToolResult/ }),
  ).toBeDefined();
  expect(
    await otherRow.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeUndefined();
  expect(
    await otherResult.find({ type: "Text", text: /engine ToolResult/ }),
  ).toBeUndefined();

  expect(await failureOf(row.press({ key: "tool-fold-call-1" }))).toBe("");
  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeUndefined();
});

test("an interrupted call and a refused one say so", async ($, on) => {
  history(on);
  const interrupted = await $.ui.mount({
    ...ROW,
    requestId: "call-2",
    props: {
      ...ROW.props,
      tool_use_id: "call-2",
      isErrored: false,
      isInterrupted: true,
    },
  });
  expect(
    await interrupted.find({ type: "Text", text: /interrupted/ }),
  ).toBeDefined();

  // Esc or a new message while a call runs stores the result a plain "No" at
  // the main conversation's permission dialog does, and the engine flags the
  // row interrupted.
  const stopped = await $.ui.mount({
    ...ROW,
    requestId: "call-2b",
    props: {
      ...ROW.props,
      tool_use_id: "call-2b",
      isInterrupted: true,
      output: "User rejected tool use",
    },
  });
  expect(
    await stopped.find({ type: "Text", text: /^\s+interrupted$/ }),
  ).toBeDefined();

  const denied = await $.ui.mount({
    ...ROW,
    requestId: "call-3",
    props: {
      ...ROW.props,
      tool_use_id: "call-3",
      output: "Error: Permission to use Bash has been denied.",
    },
  });
  expect(
    await denied.find({ type: "Text", text: /^\s+denied$/ }),
  ).toBeDefined();

  const rejected = await $.ui.mount({
    ...ROW,
    requestId: "call-3b",
    props: {
      ...ROW.props,
      tool_use_id: "call-3b",
      output: "Error: The user doesn't want to proceed with this tool use.",
    },
  });
  expect(
    await rejected.find({ type: "Text", text: /^\s+rejected$/ }),
  ).toBeDefined();
});

test("each way a call ends styles its mark alone", async ($, on) => {
  history(on);
  const cases = [
    {
      id: "call-running",
      props: { isRunning: true, isErrored: false, output: undefined },
      mark: "⋯",
      note: /^\s+running$/,
      color: "suggestion",
    },
    {
      id: "call-waiting",
      props: { isErrored: false, output: undefined },
      mark: "○",
      note: /^\s+waiting$/,
      color: "inactive",
    },
    {
      id: "call-interrupted",
      props: { isErrored: false, isInterrupted: true },
      mark: "⊘",
      note: /^\s+interrupted$/,
      color: "warning",
    },
    {
      id: "call-stopped",
      props: { isInterrupted: true, output: "User rejected tool use" },
      mark: "⊘",
      note: /^\s+interrupted$/,
      color: "warning",
    },
    {
      id: "call-rejected",
      props: {
        output: "Error: The user doesn't want to proceed with this tool use.",
      },
      mark: "⊗",
      note: /^\s+rejected$/,
      color: "permission",
    },
    {
      id: "call-denied",
      props: {
        output:
          "Error: Permission for this action was denied by the Claude Code auto mode classifier. Reason: deletes files",
      },
      mark: "⊗",
      note: /^\s+denied$/,
      color: "permission",
    },
    {
      id: "call-error",
      props: {},
      mark: "✗",
      note: /^\s+Error: remote rejected$/,
      color: "error",
    },
    {
      id: "call-success",
      props: { isErrored: false, output: "pushed" },
      mark: "✓",
      color: "success",
    },
  ];

  // The Text props that change how a run of the line looks.
  const STYLES = ["color", "backgroundColor", "dimColor", "inverse"] as const;

  for (const { id, props, mark, note, color } of cases) {
    const row = await $.ui.mount({
      ...ROW,
      requestId: id,
      props: { ...ROW.props, tool_use_id: id, ...props },
    });
    const styled = (await row.findAll({ type: "Text" }))
      .map((text) => ({
        text: text.text,
        style: Object.fromEntries(
          STYLES.filter(
            (key) => text.props[key] !== undefined && text.props[key] !== false,
          ).map((key) => [key, text.props[key]]),
        ),
      }))
      .filter(({ style }) => Object.keys(style).length > 0);

    expect({ id, styled }).toEqual({
      id,
      styled: [{ text: mark, style: { color } }],
    });

    if (note) {
      expect(await row.find({ type: "Text", text: note })).toBeDefined();
    }
  }
});

test("a failed command shows its exit code and first error line", async ($, on) => {
  history(on);
  const row = await $.ui.mount({
    ...ROW,
    requestId: "call-4",
    props: {
      ...ROW.props,
      tool_use_id: "call-4",
      output: "Exit code 2\nls: /missing: No such file or directory",
    },
  });

  expect(
    await row.find({
      type: "Text",
      text: /exit 2: ls: \/missing: No such file/,
    }),
  ).toBeDefined();
});

test("a shell's own permission error stays an error", async ($, on) => {
  history(on);
  const row = await $.ui.mount({
    ...ROW,
    requestId: "call-5",
    props: {
      ...ROW.props,
      tool_use_id: "call-5",
      output: "Exit code 1\ncat: secret: Permission denied",
    },
  });

  expect(
    await row.find({
      type: "Text",
      text: /exit 1: cat: secret: Permission denied/,
    }),
  ).toBeDefined();
  expect(await row.find({ type: "Text", text: /^\s*denied$/ })).toBeUndefined();
});

test("color codes, tabs and other control characters in a call are dropped from its line", async ($, on) => {
  history(on);
  // What Claude Code refuses in a Button or Text, and a tab and carriage
  // return, which it accepts but the terminal does not draw as one cell each.
  const UNSHOWN = /[\u0000-\u0009\u000b-\u001f\u007f-\u009f\p{Cs}\u{10EEEE}]/u;

  for (const columns of [100, 40]) {
    const id = `call-escapes-${columns}`;
    const row = await $.ui.mount({
      ...ROW,
      requestId: id,
      viewport: { columns, rows: 20 },
      props: {
        ...ROW.props,
        tool_use_id: id,
        input: {
          command: "printf \u001b[1mbold\u001b[0m\tx\u007fy\r\necho done",
        },
        output:
          "Error: Exit code 2\n\n\u001b[1mPATHS\u001b[0m: \u001b[31m1229\u001b[0m ->\t1229",
      },
    });
    const line = (await row.find({ key: `tool-fold-${id}` }))?.text;
    const texts = (await row.findAll({ type: "Text" })).map(
      (text) => text.text,
    );

    expect({
      columns,
      unshown: texts.filter((text) => UNSHOWN.test(text)),
    }).toEqual({
      columns,
      unshown: [],
    });

    if (columns === 100) {
      expect(line).toBe(
        "▸ ✗ Bash printf bold x y  exit 2: PATHS: 1229 -> 1229",
      );
    } else {
      // Every character left in the line takes one cell.
      expect(line).toStartWith("▸ ✗ Bash ");
      expect([...(line ?? "")].length).toBeLessThanOrEqual(38);
    }
  }
});

test("only Claude Code's own refusals read as rejected or denied", async ($, on) => {
  history(on);
  // What Claude Code 2.1.332 stores as the result of each refusal, with or
  // without its "Error: " prefix, then tool errors that merely contain the
  // same words. In the main conversation, a plain "No" or Esc at the dialog
  // stores "User rejected tool use", as a stop while the call runs does, and
  // marks the row interrupted; a decline of a subagent's call is rejected.
  const PROCEED =
    "The user doesn't want to proceed with this tool use. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file).";
  const cases = [
    {
      output: "User rejected tool use",
      isInterrupted: true,
      reads: "interrupted",
    },
    {
      output: `Error: ${PROCEED} To tell you how to proceed, the user said:\nuse rg`,
      reads: "rejected",
    },
    { output: PROCEED, reads: "rejected" },
    {
      output:
        "Error: The user doesn't want to take this action right now. STOP what you are doing and wait for the user to tell you how to proceed.",
      reads: "rejected",
    },
    {
      output:
        "Error: Permission for this tool use was denied. The tool use was rejected (eg. if it was a file edit, the new_string was NOT written to the file). The user said:\nnot that file",
      reads: "rejected",
    },
    {
      output:
        "Error: Permission to use Bash with command rm -rf x has been denied.",
      reads: "denied",
    },
    {
      output:
        "Error: Permission to use Bash with command cat <<'EOF'\nhi\nEOF has been denied.",
      reads: "denied",
    },
    {
      output:
        "Error: Permission to use WebFetch has been denied by your rule WebFetch(domain:example.com).",
      reads: "denied",
    },
    {
      output:
        "Error: Permission to use Bash with command sleep 1 & echo $! has been denied: the line reads $! before any background job",
      reads: "denied",
    },
    {
      output:
        "Error: Permission to use Bash has been denied because Claude Code is running in don't ask mode.",
      reads: "denied",
    },
    {
      output: "Error: Permission to edit /etc/hosts has been denied.",
      reads: "denied",
    },
    {
      output:
        "Error: Permission for this action has been denied. Reason: outside the project",
      reads: "denied",
    },
    {
      output:
        "Error: Permission for this action was denied by the Claude Code auto mode classifier. Reason: deletes files",
      reads: "denied",
    },
    {
      output:
        "Error: Permission for this command was denied by a built-in Claude Code safety check",
      reads: "denied",
    },
    {
      output:
        "Error: Permission for this tool use was denied: it requires interactive approval",
      reads: "denied",
    },
    {
      output:
        "Error: Permission for this tool use was denied. It requires approval, and this session has no approval surface",
      reads: "denied",
    },
    {
      output:
        "Error: The server-side auto mode classifier gave no verdict for this call. This is a hard failure, not a transient one.",
      reads: "denied",
    },
    {
      output:
        "Access has been denied: the path is in, or may lead into, ~/.claude/remote/run",
      reads: "denied",
    },
    {
      output:
        "Error: Permission to read /home/me/.ssh/id_ed25519 has been denied.",
      reads: "denied",
    },
    {
      output:
        "Error: Permission to read /home/me/notes has been denied (it resolves, through a symbolic link, to a path a Read rule denies).",
      reads: "denied",
    },
    {
      output:
        "Error: Agent type 'Plan' has been denied by permission rule 'Agent(Plan)' from userSettings.",
      reads: "denied",
    },
    {
      output: "Error: Permission to use Bash denied by plugin guard: no pushes",
      reads: "denied",
    },
    {
      output: "Permission to use Bash denied by plugins guard, audit",
      reads: "denied",
    },
    {
      output:
        "Error: Bash was not run: its permission check could not be completed.",
      reads: "denied",
    },
    {
      output:
        "Error: mcp__github__create_issue did not run. The automatic safety check gave no verdict on this call, and Claude Code doesn't ask for approval in its place here: timed out.",
      reads: "denied",
    },
    {
      output:
        "Error: Hook PreToolUse:mcp__github__create_issue denied this tool",
      reads: "denied",
    },
    { output: "Error: Permission denied by hook", reads: "denied" },
    {
      output: "Error: Execution stopped by PreToolUse hook: no pushes",
      reads: "denied",
    },
    { output: "Error: upload has been denied by the server", reads: "error" },
    {
      output:
        "Exit code 1\nscp: Permission to use port 22 has been denied by the remote",
      reads: "error",
    },
    { output: "Exit code 1\ncat: secret: Permission denied", reads: "error" },
    {
      output:
        "Error: fetch failed: The user doesn't want to proceed with this tool use.",
      reads: "error",
    },
    {
      output: "Error: User rejected tool use in the browser extension",
      reads: "error",
    },
    // A hook's own reason, and engine wordings quoted inside a tool's error.
    { output: "Error: no pushes to main from here", reads: "error" },
    {
      output:
        "Exit code 1\ncat: Permission to read /etc/shadow has been denied by the kernel",
      reads: "error",
    },
    {
      output: "Error: git push failed: Hook PreToolUse:Bash denied this tool",
      reads: "error",
    },
    {
      output: "Exit code 1\nhusky: Permission denied by hook pre-push",
      reads: "error",
    },
  ];

  for (const [index, { output, isInterrupted, reads }] of cases.entries()) {
    const id = `call-refusal-${index}`;
    const row = await $.ui.mount({
      ...ROW,
      requestId: id,
      props: {
        ...ROW.props,
        tool_use_id: id,
        isInterrupted: isInterrupted ?? false,
        output,
      },
    });
    const line = (await row.find({ key: `tool-fold-${id}` }))?.text ?? "";
    const shown = line.startsWith("▸ ✗ ")
      ? "error"
      : (/^▸ [⊗⊘] .* {2}(rejected|denied|interrupted)$/.exec(line)?.[1] ??
        line);

    expect({ output, shown }).toEqual({ output, shown: reads });
  }
});

test("a line fits a narrow conversation, counting wide characters as two cells", async ($, on) => {
  history(on);
  const cells = (text: string) =>
    [...text].reduce(
      (sum, char) => sum + ((char.codePointAt(0) ?? 0) >= 0x2e80 ? 2 : 1),
      0,
    );
  const cases = [
    {
      id: "call-cjk",
      command: `echo ${"你好世界".repeat(10)}`,
      isErrored: false,
    },
    {
      id: "call-long-error",
      command: `ls /missing/${"deep/".repeat(20)}`,
      isErrored: true,
    },
  ];

  for (const { id, command, isErrored } of cases) {
    const row = await $.ui.mount({
      ...ROW,
      requestId: id,
      viewport: { columns: 40, rows: 20 },
      props: {
        ...ROW.props,
        tool_use_id: id,
        input: { command },
        isErrored,
        output: "Exit code 2\nls: cannot access '/missing': No such file",
      },
    });
    const line = (await row.find({ key: `tool-fold-${id}` }))?.text ?? "";

    expect(cells(line)).toBeLessThanOrEqual(38);
    expect(line).toMatch(/^▸ [✓✗] Bash /);

    if (isErrored) {
      expect(line).toMatch(/exit 2: /);
    }
  }

  // An MCP tool's label is longer than most notes leave room for: the label
  // gives way, and every outcome's note still shows.
  const outcomes = [
    { props: { isErrored: false, output: "ok" }, mark: "✓" },
    {
      props: { output: "Error: tab 7 is not in the window group it was in" },
      mark: "✗",
      note: / {2}Error: tab/,
    },
    {
      props: { isErrored: false, isInterrupted: true },
      mark: "⊘",
      note: / {2}interrupted$/,
    },
    {
      props: {
        output: "Error: The user doesn't want to proceed with this tool use.",
      },
      mark: "⊗",
      note: / {2}rejected$/,
    },
    {
      props: { output: "Error: Permission to use Bash has been denied." },
      mark: "⊗",
      note: / {2}denied$/,
    },
    {
      props: { isRunning: true, isErrored: false, output: undefined },
      mark: "⋯",
      note: / {2}running$/,
    },
    {
      props: { isErrored: false, output: undefined },
      mark: "○",
      note: / {2}waiting$/,
    },
  ];

  for (const [index, { props, mark, note }] of outcomes.entries()) {
    const id = `call-mcp-${index}`;
    const row = await $.ui.mount({
      ...ROW,
      requestId: id,
      viewport: { columns: 40, rows: 20 },
      props: {
        ...ROW.props,
        tool_use_id: id,
        tool: "mcp__claude-in-chrome__read_console_messages",
        input: { tabId: "tab-7", pattern: "TypeError" },
        ...props,
      },
    });
    const line = (await row.find({ key: `tool-fold-${id}` }))?.text ?? "";

    expect({ line, cells: cells(line) <= 38 }).toEqual({ line, cells: true });
    expect(line).toStartWith(`▸ ${mark} claude-`);

    if (note) {
      expect(line).toMatch(note);
    }
  }
});

test("other surfaces keep the engine row", async ($, on) => {
  on("ui.render", ($, e) => {
    const { Text } = $.ui.resolve(e);

    return <Text>engine {e.component}</Text>;
  });

  const row = await $.ui.mount({ ...ROW, surface: "desktop" });

  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeDefined();
});

test("a count line of reads and searches unfolds into one line per call", async ($, on) => {
  const seen: boolean[] = [];
  on("ui.render", ($, e) => {
    if (e.component === "ToolGroup") {
      seen.push(e.props.isExpanded);
    }
    const { Text } = $.ui.resolve(e);

    return <Text>engine {e.component}</Text>;
  });

  const group = {
    plugin: "tool-fold",
    component: "ToolGroup",
    requestId: "group-1",
    props: { calls: [], isActive: false, isExpanded: false },
  } as const;

  await $.ui.mount({ ...group, surface: "terminal" });
  await $.ui.mount({ ...group, surface: "desktop" });

  expect(seen).toEqual([true, false]);
});

test("/tool-fold off leaves calls as Claude Code draws them until it is switched back", async ($, on) => {
  history(on);
  const seen: boolean[] = [];
  on("ui.render", ($, e) => {
    if (e.component === "ToolGroup") {
      seen.push(e.props.isExpanded);
    }
    const { Text } = $.ui.resolve(e);

    return <Text>engine {e.component}</Text>;
  });

  const shown = await $.command.run({ ...COMMAND, args: "off" });
  expect(shown.text).toMatch(/drawn as Claude Code draws them/);

  const row = await $.ui.mount(ROW);
  const result = await $.ui.mount(RESULT);
  await $.ui.mount({
    plugin: "tool-fold",
    component: "ToolGroup",
    requestId: "group-1",
    surface: "terminal",
    props: { calls: [], isActive: false, isExpanded: false },
  });

  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeDefined();
  expect(
    await row.find({ type: "Text", text: /remote rejected/ }),
  ).toBeUndefined();
  expect(
    await result.find({ type: "Text", text: /engine ToolResult/ }),
  ).toBeDefined();
  expect(seen).toEqual([false]);

  const folded = await $.command.run({ ...COMMAND, args: "" });
  expect(folded.text).toMatch(/folded to one line/);

  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeUndefined();
  expect(
    await result.find({ type: "Text", text: /engine ToolResult/ }),
  ).toBeUndefined();

  const unfolded = await $.command.run({ ...COMMAND, args: "" });
  expect(unfolded.text).toMatch(/drawn as Claude Code draws them/);

  const usage = await $.command.run({ ...COMMAND, args: "maybe" });
  expect(usage.text).toMatch(/^Usage: \/tool-fold \[on\|off\]/);
  expect(
    await row.find({ type: "Text", text: /engine ToolUse/ }),
  ).toBeDefined();
});

// The blank row above a call: the top margin of the Box holding its line.
async function gapOf(
  $: Parameters<TestBody>[0],
  id: string,
  props: Record<string, unknown> = {},
) {
  const row = await $.ui.mount({
    ...ROW,
    requestId: id,
    props: { ...ROW.props, tool_use_id: id, ...props },
  });

  const gap = (await row.find({ type: "Box" }))?.props.marginTop ?? 0;
  await row.unmount();

  return gap;
}

test("a resumed history gets a gap above each run of calls, none inside it", async ($, on) => {
  history(on, [
    { role: "user", text: "check the repo" },
    { role: "assistant", text: "Reading two files." },
    { role: "assistant", calls: ["old-a"] },
    { role: "user", results: ["old-a"] },
    { role: "assistant", calls: ["old-b"] },
    { role: "user", results: ["old-b"] },
    { role: "assistant", text: "Now a command." },
    { role: "assistant", calls: ["old-c", "old-d"] },
    { role: "user", results: ["old-c", "old-d"] },
    { role: "user", text: "and again" },
    { role: "assistant", calls: ["old-e"] },
  ]);

  expect(await gapOf($, "old-a")).toBe(1);
  expect(await gapOf($, "old-b")).toBe(0);
  expect(await gapOf($, "old-c")).toBe(1);
  expect(await gapOf($, "old-d")).toBe(0);
  expect(await gapOf($, "old-e")).toBe(1);
});

test("a live call is drawn before it joins the history and still gets its gap", async ($, on) => {
  const rows = history(on, [{ role: "user", text: "go" }]);
  const live = { output: undefined, isRunning: true, isErrored: false };

  expect(await gapOf($, "live-a", live)).toBe(1);
  // A second call drawn before the first joins the history answers as the
  // first did, until it joins.
  expect(await gapOf($, "live-b", live)).toBe(1);

  rows.push(
    { role: "assistant", calls: ["live-a"] },
    { role: "user", results: ["live-a"] },
    { role: "assistant", calls: ["live-b"] },
    { role: "user", results: ["live-b"] },
    { role: "assistant", text: "One more." },
  );

  expect(await gapOf($, "live-c", live)).toBe(1);
  expect(await gapOf($, "live-a")).toBe(1);
  expect(await gapOf($, "live-b")).toBe(0);
});

test("a history that was cleared is read again from its start", async ($, on) => {
  const rows = history(on, [
    { role: "user", text: "first" },
    { role: "assistant", calls: ["before-a"] },
    { role: "user", results: ["before-a"] },
  ]);
  const live = { output: undefined, isRunning: true, isErrored: false };

  expect(await gapOf($, "before-a")).toBe(1);

  rows.splice(0, rows.length, { role: "user", text: "after /clear" });

  expect(await gapOf($, "after-a", live)).toBe(1);
});

test("a call outside the main history gets no gap", async ($, on) => {
  history(on, [{ role: "user", text: "go" }]);

  expect(await gapOf($, "subagent-a")).toBe(0);
});

// The blank row above a call `$.ui.mount` drew, as it is drawn now.
async function gapNow(row: { find: Mounted["find"] }) {
  return (await row.find({ type: "Box" }))?.props.marginTop ?? 0;
}

test("a live call of a viewed agent's transcript leaves the main conversation its gap", async ($, on) => {
  const rows = history(on, [{ role: "user", text: "go" }]);
  const live = { output: undefined, isRunning: true, isErrored: false };
  const mount = (id: string) =>
    $.ui.mount({
      ...ROW,
      requestId: id,
      props: { ...ROW.props, tool_use_id: id, ...live },
    });

  // Nothing tells an agent's live row from main's, so both answer from the
  // newest row of main's history until main's call joins it.
  const agentCall = await mount("agent-a");
  const mainCall = await mount("main-a");
  expect(await gapNow(agentCall)).toBe(1);
  expect(await gapNow(mainCall)).toBe(1);

  rows.push(
    { role: "assistant", calls: ["main-a"] },
    { role: "user", results: ["main-a"] },
  );
  await mainCall.redraw({ ...ROW.props, tool_use_id: "main-a" });
  await agentCall.redraw({ ...ROW.props, tool_use_id: "agent-a" });

  expect(await gapNow(mainCall)).toBe(1);
  expect(await gapNow(agentCall)).toBe(0);
});

// A subagent's report delivered to the main conversation, drawn as the
// person's message under the id of the attachment row that stores it.
const DELIVERY = {
  plugin: "tool-fold",
  component: "UserMessage",
  requestId: "delivery-1",
  surface: "terminal",
  props: {
    text: "Found three call sites.",
    origin: { kind: "peer" },
    isExpanded: false,
    from: { name: "general-purpose" },
  },
} as const;

test("the first call after a delivered message gets a gap, even one a resumed session drew first", async ($, on) => {
  const invalidated: string[] = [];
  on("ui.invalidate", (_, e, next) => {
    invalidated.push(e.event);

    return next(e);
  });
  history(
    on,
    [
      { role: "user", text: "go" },
      { role: "assistant", calls: ["resumed-a"] },
      { role: "user", results: ["resumed-a"] },
      // A reply's row with neither text nor calls, as Claude Code stores some.
      { role: "assistant" },
      { role: "assistant", calls: ["resumed-b"] },
    ],
    { anchors: { "delivery-1": 3 } },
  );
  const live = { output: undefined, isRunning: true, isErrored: false };

  // A resumed session draws its calls before its messages.
  const resumedB = await $.ui.mount({
    ...ROW,
    requestId: "resumed-b",
    props: { ...ROW.props, tool_use_id: "resumed-b" },
  });
  expect(await gapNow(resumedB)).toBe(0);

  // The prompt's row is in the history, which already gave its call the gap.
  await $.ui.mount({ ...DELIVERY, requestId: "row-0" });
  expect(invalidated).toEqual([]);

  const delivery = await $.ui.mount(DELIVERY);
  expect(invalidated).toEqual(["ui.render"]);
  expect(await gapNow(resumedB)).toBe(1);
  expect(await gapOf($, "resumed-a")).toBe(1);
  expect(await gapOf($, "resumed-c", live)).toBe(0);

  await delivery.redraw();
  expect(invalidated).toEqual(["ui.render"]);
});

test("a delivered message nothing has followed yet gives the next call a gap", async ($, on) => {
  const rows = history(
    on,
    [
      { role: "user", text: "go" },
      { role: "assistant", calls: ["live-a"] },
      { role: "user", results: ["live-a"] },
    ],
    { anchors: { "delivery-1": 3 } },
  );
  const live = { output: undefined, isRunning: true, isErrored: false };

  await $.ui.mount(DELIVERY);

  expect(await gapOf($, "live-c", live)).toBe(1);

  rows.push({ role: "assistant", calls: ["live-c"] });

  expect(await gapOf($, "live-d", live)).toBe(0);
  expect(await gapOf($, "live-c")).toBe(1);
});

test("a message drawn under an id that anchors nowhere changes nothing until it anchors", async ($, on) => {
  const anchors: Record<string, number> = {};
  history(
    on,
    [
      { role: "user", text: "go" },
      { role: "assistant", calls: ["live-a"] },
      { role: "user", results: ["live-a"] },
    ],
    { anchors },
  );
  const live = { output: undefined, isRunning: true, isErrored: false };

  const delivery = await $.ui.mount(DELIVERY);

  expect(await gapOf($, "live-c", live)).toBe(0);

  anchors["delivery-1"] = 3;
  await delivery.redraw();

  expect(await gapOf($, "live-c", live)).toBe(1);
});

test("a message the history holds reads nothing after it; a delivered one reads once", async ($, on) => {
  const afterReads: string[] = [];
  const rows = history(
    on,
    [
      { role: "user", text: "go" },
      { role: "assistant", calls: ["held-a"] },
      { role: "user", results: ["held-a"] },
    ],
    {
      anchors: { "delivery-1": 3 },
      afterReads,
    },
  );
  const live = { output: undefined, isRunning: true, isErrored: false };

  // Drawn before any call: the rows read first settle the prompt itself.
  await $.ui.mount({ ...DELIVERY, requestId: "row-0" });
  const delivery = await $.ui.mount(DELIVERY);
  await delivery.redraw();

  // Drawn after the rows read so far: the catch-up read settles it.
  rows.push({ role: "user", text: "again" });
  await $.ui.mount({ ...DELIVERY, requestId: "row-3" });

  expect(afterReads.filter((id) => id === "row-0" || id === "row-3")).toEqual(
    [],
  );
  expect(afterReads.filter((id) => id === "delivery-1")).toEqual([
    "delivery-1",
  ]);
  expect(await gapOf($, "held-a")).toBe(1);
  expect(await gapOf($, "live-b", live)).toBe(1);
});

test("a call older than the rows read first gets its gap when the message before it is drawn", async ($, on) => {
  const invalidated: string[] = [];
  on("ui.invalidate", (_, e, next) => {
    invalidated.push(e.event);

    return next(e);
  });
  history(
    on,
    [
      { role: "user", text: "old prompt" },
      { role: "assistant", calls: ["old-a"] },
      { role: "user", results: ["old-a"] },
      { role: "assistant", text: "Done." },
    ],
    { newest: 1 },
  );

  // A resumed session draws its calls before its messages.
  const oldA = await $.ui.mount({
    ...ROW,
    requestId: "old-a",
    props: { ...ROW.props, tool_use_id: "old-a" },
  });
  expect(await gapNow(oldA)).toBe(0);

  await $.ui.mount({ ...DELIVERY, requestId: "row-0" });
  expect(invalidated).toEqual(["ui.render"]);

  await oldA.redraw();
  expect(await gapNow(oldA)).toBe(1);
});

// A summary of the model's thinking, drawn as a reply's text under the id of
// the history row that stores the thinking, a row without text.
const SUMMARY = {
  plugin: "tool-fold",
  component: "AssistantMessage",
  requestId: "row-1",
  surface: "terminal",
  props: {
    text: "Checking which plugins add the flag.",
    isFirstOfReply: true,
    isSummary: true,
  },
} as const;

test("the first call after a summary of the model's thinking gets a gap, even one drawn first", async ($, on) => {
  const invalidated: string[] = [];
  on("ui.invalidate", (_, e, next) => {
    invalidated.push(e.event);

    return next(e);
  });
  const afterReads: string[] = [];
  history(
    on,
    [
      { role: "user", text: "go" },
      { role: "assistant", calls: ["think-a"] },
      { role: "user", results: ["think-a"] },
      // Thinking drawn as a summary, then thinking the terminal hides.
      { role: "assistant" },
      { role: "assistant", calls: ["think-b"] },
      { role: "user", results: ["think-b"] },
      { role: "assistant" },
      { role: "assistant", calls: ["think-c"] },
    ],
    { afterReads },
  );

  // A resumed session draws its calls before its messages.
  const thinkB = await $.ui.mount({
    ...ROW,
    requestId: "think-b",
    props: { ...ROW.props, tool_use_id: "think-b" },
  });
  expect(await gapNow(thinkB)).toBe(0);

  // A reply's own text is in the history already and changes nothing.
  await $.ui.mount({
    ...SUMMARY,
    requestId: "row-0",
    props: { ...SUMMARY.props, isSummary: undefined },
  });
  expect(invalidated).toEqual([]);

  const summary = await $.ui.mount({ ...SUMMARY, requestId: "row-3" });
  expect(invalidated).toEqual(["ui.render"]);
  expect(await gapNow(thinkB)).toBe(1);

  await summary.redraw();
  expect(invalidated).toEqual(["ui.render"]);
  expect(afterReads).not.toContain("row-3");
  expect(await gapOf($, "think-a")).toBe(1);
  expect(await gapOf($, "think-c")).toBe(0);
});

test("a summary nothing has followed yet gives the next call a gap", async ($, on) => {
  const rows = history(on, [
    { role: "user", text: "go" },
    { role: "assistant", calls: ["live-a"] },
    { role: "user", results: ["live-a"] },
    { role: "assistant" },
  ]);
  const live = { output: undefined, isRunning: true, isErrored: false };

  expect(await gapOf($, "live-b", live)).toBe(0);

  await $.ui.mount({ ...SUMMARY, requestId: "row-3" });

  expect(await gapOf($, "live-b", live)).toBe(1);

  rows.push({ role: "assistant", calls: ["live-b"] });

  expect(await gapOf($, "live-b")).toBe(1);
  expect(await gapOf($, "live-c", live)).toBe(0);
});

test("a summary followed by text leaves the text to start the run", async ($, on) => {
  const invalidated: string[] = [];
  on("ui.invalidate", (_, e, next) => {
    invalidated.push(e.event);

    return next(e);
  });
  history(on, [
    { role: "user", text: "go" },
    { role: "assistant" },
    { role: "assistant", text: "Reading one file." },
    { role: "assistant", calls: ["text-a"] },
  ]);

  await $.ui.mount({ ...SUMMARY, requestId: "row-1" });

  expect(invalidated).toEqual([]);
  expect(await gapOf($, "text-a")).toBe(1);
});
