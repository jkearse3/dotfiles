export type Inline =
  | { kind: "text" | "code"; text: string }
  | { kind: "link"; href: string; text: string }
  | { kind: "strong" | "emphasis" | "strike"; children: Inline[] };

export type Block =
  | { kind: "heading"; level: number; content: Inline[] }
  | { kind: "item"; indent: number; marker: string; content: Inline[] }
  | { kind: "paragraph"; indent: number; content: Inline[] }
  | { kind: "quote"; content: Inline[] }
  | { kind: "rule" };

const INLINE = new RegExp(
  [
    String.raw`\\(?<escaped>[\\\x60*_{}\[\]()#+\-.!~|<>])`,
    String.raw`(?<ticks>\x60+)(?<code>[\s\S]*?[^\x60])\k<ticks>(?!\x60)`,
    String.raw`\*\*(?=\S)(?<strong>[\s\S]*?\S)\*\*(?!\*)`,
    String.raw`~~(?=\S)(?<strike>[\s\S]*?\S)~~`,
    String.raw`\*(?=[^\s*])(?<star>[^*]*[^\s*])\*(?!\*)`,
    String.raw`(?<![\w_])_(?=[^\s_])(?<under>[^_]*[^\s_])_(?![\w_])`,
    String.raw`(?<!!)\[(?<label>[^\]\n]+)\]\((?<href>[^()\s]*(?:\([^()\s]*\)[^()\s]*)*)\)`,
    String.raw`(?<url>https?:\/\/[^\s<>\x60*]*[^\s<>\x60*.,;:!?)\]'"])`,
  ].join("|"),
  "g",
);

/** Reads inline markdown. Marks with no partner stay as written. */
export const parseInline = (source: string): Inline[] => {
  const nodes: Inline[] = [];
  let end = 0;

  const addText = (text: string) => {
    const last = nodes.at(-1);

    if (last?.kind === "text") {
      last.text += text;
    } else if (text !== "") {
      nodes.push({ kind: "text", text });
    }
  };

  for (const match of source.matchAll(INLINE)) {
    const { escaped, code, strong, strike, star, under, label, href, url } =
      match.groups!;
    const emphasis = star ?? under;
    addText(source.slice(end, match.index));
    end = match.index + match[0].length;

    if (escaped !== undefined) {
      addText(escaped);
    } else if (code !== undefined) {
      nodes.push({ kind: "code", text: code.replace(/^ (.*\S.*) $/, "$1") });
    } else if (strong !== undefined) {
      nodes.push({ kind: "strong", children: parseInline(strong) });
    } else if (strike !== undefined) {
      nodes.push({ kind: "strike", children: parseInline(strike) });
    } else if (emphasis !== undefined) {
      nodes.push({ kind: "emphasis", children: parseInline(emphasis) });
    } else if (url !== undefined) {
      nodes.push({ kind: "link", href: url, text: url });
    } else if (label !== undefined && href !== undefined) {
      const text = label.replace(/[`*]/g, "");
      if (/^(https?|file):/.test(href)) {
        nodes.push({ kind: "link", href, text });
      } else {
        addText(text);
      }
    }
  }

  addText(source.slice(end));
  return nodes;
};

/** Markdown this parser leaves to Claude Code's own renderer. */
const UNSUPPORTED = [
  /^\s*(`{3,}|~{3,})/m, // a fence inside a list
  /^\s*\|.*\|\s*$/m, // a table inside a list
  /^\s*\[[^\]]+\]:\s/m, // a link definition
  /^\s*<\/?[a-z]/im, // HTML
  /^(=+|-+)\s*$(?<=\S\n[=-]+\s*)/m, // an underlined heading
  /!\[/, // an image
  /^\s*>\s*([-*+>#]|\d+\.)\s?/m, // structure inside a quote
];

const HEADING = /^(#{1,6})\s+(.*?)\s*#*$/;
const ITEM = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/;
const RULE = /^\s*([-*_])(\s*\1){2,}\s*$/;
const QUOTE = /^\s*>\s?(.*)$/;

type RawBlock =
  | { kind: "heading"; level: number; source: string }
  | { kind: "item"; indent: number; marker: string; source: string }
  | { kind: "paragraph"; indent: number; source: string }
  | { kind: "quote"; source: string }
  | { kind: "rule"; source: "" };

const readLine = (line: string): RawBlock => {
  const heading = HEADING.exec(line);
  const item = ITEM.exec(line);
  const quote = QUOTE.exec(line);

  if (RULE.test(line)) {
    return { kind: "rule", source: "" };
  }
  if (heading !== null) {
    return { kind: "heading", level: heading[1]!.length, source: heading[2]! };
  }
  if (item !== null) {
    return {
      kind: "item",
      indent: item[1]!.length,
      marker: item[2]!,
      source: item[3]!,
    };
  }
  if (quote !== null) {
    return { kind: "quote", source: quote[1]! };
  }
  return {
    kind: "paragraph",
    indent: line.length - line.trimStart().length,
    source: line.trim(),
  };
};

/**
 * Reads prose into groups of blocks, one group per run between blank lines.
 * Returns undefined for markdown it does not support.
 */
export const parseProse = (markdown: string): Block[][] | undefined => {
  if (UNSUPPORTED.some((pattern) => pattern.test(markdown))) {
    return undefined;
  }

  return markdown
    .split(/\n(?:[ \t]*\n)+/)
    .filter((group) => group.trim() !== "")
    .map((group) => {
      const blocks: RawBlock[] = [];

      for (const line of group.split("\n")) {
        const block = readLine(line);
        const last = blocks.at(-1);
        const isContinued =
          last !== undefined &&
          block.kind === "paragraph" &&
          last.kind !== "heading" &&
          last.kind !== "rule";

        if (isContinued) {
          last.source += `\n${block.source}`;
        } else {
          blocks.push(block);
        }
      }

      return blocks.map(({ source, ...block }): Block =>
        block.kind === "rule"
          ? block
          : { ...block, content: parseInline(source) },
      );
    });
};
