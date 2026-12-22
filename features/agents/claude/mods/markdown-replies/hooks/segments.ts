/** A run of a reply's markdown: the mod draws prose and tables, Claude
 * Code's engine the rest. */
export type Segment = { kind: "prose" | "table" | "engine"; text: string };

const FENCE = /^(\s*)(`{3,}|~{3,})(.*)$/;
const TABLE_RULE = /^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;

const isTableStart = (line: string, following: string | undefined): boolean =>
  /^\S/.test(line) &&
  line.includes("|") &&
  following !== undefined &&
  following.includes("|") &&
  TABLE_RULE.test(following);

/**
 * Splits markdown into prose, top-level tables, and top-level fences.
 * Indented fences stay with their prose, since they may belong to a list item.
 */
export const splitSegments = (markdown: string): Segment[] => {
  const segments: { kind: Segment["kind"]; lines: string[] }[] = [];
  const lines = markdown.split("\n");
  let fence: { marker: string; kind: Segment["kind"] } | undefined;
  let isInTable = false;

  const add = (kind: Segment["kind"], line: string, startsBlock = false) => {
    const last = segments.at(-1);

    if (last === undefined || last.kind !== kind || startsBlock) {
      segments.push({ kind, lines: [line] });
    } else {
      last.lines.push(line);
    }
  };

  lines.forEach((line, index) => {
    const match = FENCE.exec(line);

    if (fence !== undefined) {
      add(fence.kind, line);
      const isClosing =
        match !== null &&
        match[2]!.startsWith(fence.marker) &&
        match[3]!.trim() === "";

      if (isClosing) {
        fence = undefined;
      }
      return;
    }

    // A backtick in the info string makes the line inline code, not a fence.
    if (
      match !== null &&
      !(match[2]!.startsWith("`") && match[3]!.includes("`"))
    ) {
      const kind = match[1] === "" ? "engine" : "prose";
      fence = { marker: match[2]!, kind };
      isInTable = false;
      add(kind, line, kind === "engine");
      return;
    }

    if (isInTable && line.trim() !== "") {
      add("table", line);
      return;
    }

    isInTable = isTableStart(line, lines[index + 1]);
    add(isInTable ? "table" : "prose", line, isInTable);
  });

  return segments
    .map(({ kind, lines }) => ({
      kind,
      text: lines
        .join("\n")
        .replace(/^(?:[ \t]*\n)+/, "")
        .trimEnd(),
    }))
    .filter(({ text }) => text !== "");
};
