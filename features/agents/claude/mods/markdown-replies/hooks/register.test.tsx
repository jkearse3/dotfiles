import { expect, test } from "claude-code/testing";

import { parseInline, parseProse } from "./prose";
import { splitSegments } from "./segments";
import { parseTable } from "./table";

const message = (text: string) =>
  ({
    plugin: "markdown-replies",
    surface: "terminal",
    component: "AssistantMessage",
    requestId: "reply",
    viewport: { columns: 200, rows: 50 },
    props: { text, isFirstOfReply: true },
  }) as const;

test("fences, tables, and prose are told apart", () => {
  const code = "```sh\n| a | b |\n\necho hi\n```";
  const table = "| a | b |\n| - | - |\n| 1 | 2 |";

  expect(splitSegments(`Hello.\n\n${code}\nThen\n\n${table}\n\nBye.`)).toEqual([
    { kind: "prose", text: "Hello." },
    { kind: "engine", text: code },
    { kind: "prose", text: "Then" },
    { kind: "table", text: table },
    { kind: "prose", text: "Bye." },
  ]);
});

test("a fence inside a list item stays with its list", () => {
  const list = "1. Run:\n\n   ```sh\n   ls\n   ```\n\n2. Done";
  expect(splitSegments(list)).toEqual([{ kind: "prose", text: list }]);
});

test("an unclosed fence runs to the end", () => {
  expect(splitSegments("Hi\n\n````md\n```\nx")).toEqual([
    { kind: "prose", text: "Hi" },
    { kind: "engine", text: "````md\n```\nx" },
  ]);
});

test("inline marks are read, and lone marks stay as written", () => {
  expect(parseInline("Use **`x` now** or 2 * 3 in snake_case_name")).toEqual([
    { kind: "text", text: "Use " },
    {
      kind: "strong",
      children: [
        { kind: "code", text: "x" },
        { kind: "text", text: " now" },
      ],
    },
    { kind: "text", text: " or 2 * 3 in snake_case_name" },
  ]);
  expect(parseInline("See [docs](https://a.dev/b_(c)).")).toEqual([
    { kind: "text", text: "See " },
    { kind: "link", href: "https://a.dev/b_(c)", text: "docs" },
    { kind: "text", text: "." },
  ]);
  expect(parseInline("`**raw**`")).toEqual([{ kind: "code", text: "**raw**" }]);
});

test("prose is read into blocks", () => {
  expect(parseProse("## Plan\n\n1. One\n   more\n   - Two")).toEqual([
    [{ kind: "heading", level: 2, content: [{ kind: "text", text: "Plan" }] }],
    [
      {
        kind: "item",
        indent: 0,
        marker: "1.",
        content: [{ kind: "text", text: "One\nmore" }],
      },
      {
        kind: "item",
        indent: 3,
        marker: "-",
        content: [{ kind: "text", text: "Two" }],
      },
    ],
  ]);
});

test("markdown the parser does not support goes to the engine", () => {
  for (const text of [
    "- a\n  ```\n  b\n  ```",
    "Title\n---",
    "[a]: https://a.dev",
    "<b>x</b>",
  ]) {
    expect(parseProse(text)).toBeUndefined();
  }
});

test("a reply keeps its heading and quote marks and leaves code to the engine", async ($) => {
  const ui = await $.ui.mount(
    message(
      "# Title\n\nHello **bold** `code` [docs](https://a.dev).\n\n- item\n\n> quoted\n\n---\n\n```sh\nls\n```",
    ),
  );
  expect((await ui.find({ type: "Text", text: /^bold$/ }))?.text).toBe("bold");
  expect(await ui.find({ type: "Text", text: /^# Title$/ })).toBeDefined();
  expect(await ui.find({ type: "Text", text: /^>$/ })).toBeDefined();
  expect(await ui.find({ type: "Text", text: /^———$/ })).toBeDefined();
  expect(await ui.find({ type: "Text", text: /^•$/ })).toBeDefined();
  expect(await ui.find({ type: "Link" })).toBeDefined();
  expect(await ui.find({ type: "Markdown", text: /ls/ })).toBeDefined();
  expect(await ui.find({ type: "Markdown", text: /Hello/ })).toBeUndefined();
  await ui.unmount();
});

test("reply text uses the theme roles for Tokyo Night markdown", async ($) => {
  const reply = message(
    "## Title\n\n**bold** and *italic* with `code` and [docs](https://a.dev).\n\n- bullet\n1. numbered\n\n> quoted",
  );
  // Omit the leading reply dot so the only bullet belongs to the list.
  const ui = await $.ui.mount({
    ...reply,
    props: { ...reply.props, isFirstOfReply: false },
  });
  const style = async (text: RegExp) =>
    (await ui.find({ type: "Text", text }))?.props;

  expect(await style(/^## Title$/)).toMatchObject({
    color: "merged",
    weight: "bold",
  });
  expect(await style(/^bold$/)).toMatchObject({
    color: "claude",
    weight: "bold",
  });
  expect(await style(/^italic$/)).toMatchObject({
    color: "warning",
    italic: true,
  });
  expect(await style(/^code$/)).toMatchObject({ color: "success" });
  expect(await style(/^docs$/)).toMatchObject({
    color: "planMode",
    underline: true,
  });
  expect(await style(/^•$/)).toMatchObject({ color: "suggestion" });
  expect(await style(/^1\.$/)).toMatchObject({ color: "planMode" });
  expect(await style(/^>$/)).toMatchObject({ color: "warning" });
  expect(await style(/^quoted$/)).toMatchObject({ color: "warning" });
  await ui.unmount();
});

test("a table is fitted to the space, and one that cannot be is declined", () => {
  const text = "| a | n |\n| --- | ---: |\n| some long words here | 1 \\| 2 |";

  expect(parseTable(text, 80)?.columns).toEqual([
    { width: 20, isRight: false },
    { width: 5, isRight: true },
  ]);
  expect(parseTable(text, 18)?.columns).toEqual([
    { width: 11, isRight: false },
    { width: 5, isRight: true },
  ]);
  expect(parseTable(text, 10)).toBeUndefined();
  expect(parseTable("| a |\n| - |\n| 漢字 |", 80)).toBeUndefined();
});

test("a table draws with rules between its rows", async ($) => {
  const ui = await $.ui.mount(
    message("| a | b |\n| - | - |\n| 1 | 2 |\n| 3 | 4 |"),
  );
  expect((await ui.find({ type: "Text", text: /^a$/ }))?.props).toMatchObject({
    color: "text",
    weight: "bold",
  });
  expect(await ui.find({ type: "Text", text: /^━ {2}━$/ })).toBeDefined();
  expect(await ui.find({ type: "Text", text: /^─ {2}─$/ })).toBeDefined();
  expect(await ui.find({ type: "Markdown" })).toBeUndefined();
  await ui.unmount();
});
