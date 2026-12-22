import { parseInline } from "./prose";
import type { Inline } from "./prose";

export type Column = { width: number; isRight: boolean };
export type Table = {
  columns: Column[];
  header: Inline[][];
  rows: Inline[][][];
};

/** Blank columns between two columns of a table. */
export const COLUMN_GAP = 2;
const MIN_COLUMN = 8;

/** Characters that take two terminal cells, which `length` counts wrongly. */
const WIDE =
  /[\u1100-\u115f\u2e80-\ua4cf\uac00-\ud7a3\uf900-\ufaff\ufe30-\ufe6f\uff00-\uff60]|\p{Extended_Pictographic}/u;

const splitRow = (line: string): string[] =>
  line
    .trim()
    .replace(/^\|/, "")
    .replace(/(?<!\\)\|$/, "")
    .split(/(?<!\\)\|/)
    .map((cell) => cell.trim().replaceAll("\\|", "|"));

const lengthOf = (nodes: readonly Inline[]): number =>
  nodes.reduce(
    (total, node) =>
      total + ("children" in node ? lengthOf(node.children) : node.text.length),
    0,
  );

/**
 * Reads a table and fits its columns to the space, narrowing the widest first.
 * Returns undefined for a table it cannot lay out.
 */
export const parseTable = (
  markdown: string,
  available: number,
): Table | undefined => {
  const [head, rule, ...body] = markdown.split("\n");

  if (head === undefined || rule === undefined || WIDE.test(markdown)) {
    return undefined;
  }

  const header = splitRow(head).map(parseInline);
  const alignments = splitRow(rule);

  if (alignments.length !== header.length) {
    return undefined;
  }

  const rows = body.map((line) => {
    const cells = splitRow(line);
    return header.map((_, index) => parseInline(cells[index] ?? ""));
  });
  const columns = header.map((cell, index) => ({
    width: Math.max(
      1,
      ...[cell, ...rows.map((row) => row[index]!)].map(lengthOf),
    ),
    isRight:
      /[^:]:$/.test(alignments[index]!) && !alignments[index]!.startsWith(":"),
  }));
  const room = available - COLUMN_GAP * (columns.length - 1);

  if (room < MIN_COLUMN * columns.length) {
    return undefined;
  }

  let excess = columns.reduce((total, { width }) => total + width, 0) - room;

  for (; excess > 0; excess -= 1) {
    columns.reduce((widest, column) =>
      column.width > widest.width ? column : widest,
    ).width -= 1;
  }

  return { columns, header, rows };
};
