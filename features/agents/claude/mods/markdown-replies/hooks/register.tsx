import type { Register } from "claude-code";

import { palette } from "./palette";
import { parseProse } from "./prose";
import type { Block, Inline } from "./prose";
import { splitSegments } from "./segments";
import { COLUMN_GAP, parseTable } from "./table";

const MIN_COLUMNS = 20;

const columnsOption = (value: unknown, fallback: number): number =>
  typeof value === "number" && value >= 0 ? Math.floor(value) : fallback;

export const register: Register = (on, options) => {
  const leftMargin = columnsOption(options.leftMargin, 2);
  const spaceAbove = columnsOption(options.spaceAbove, 1);

  on("ui.render", { component: "AssistantMessage" }, ($, e, next) => {
    // The engine marks a summary row itself, and a tree drawn here loses that.
    if (
      e.surface !== "terminal" ||
      e.viewport === undefined ||
      e.props.isSummary
    ) {
      return next(e);
    }

    const available = e.viewport.columns - leftMargin;
    const segments = splitSegments(e.props.text);

    if (available < MIN_COLUMNS || segments.length === 0) {
      return next(e);
    }

    const { Box, Link, Markdown, Text } = $.ui.resolve(e);

    const drawInline = (nodes: readonly Inline[]) =>
      nodes.map((node) => {
        switch (node.kind) {
          case "text":
            return node.text;
          case "code":
            return <Text color={palette.code}>{node.text}</Text>;
          case "link":
            return (
              <Text color={palette.link} underline>
                <Link href={node.href} label={node.text} />
              </Text>
            );
          case "strong":
            return (
              <Text weight="bold" color={palette.strong}>
                {drawInline(node.children)}
              </Text>
            );
          case "emphasis":
            return (
              <Text italic color={palette.emphasis}>
                {drawInline(node.children)}
              </Text>
            );
          case "strike":
            return <Text strikethrough>{drawInline(node.children)}</Text>;
        }
      });

    const drawBlock = (block: Block) => {
      switch (block.kind) {
        case "heading":
          return (
            <Text
              color={palette.heading}
              weight={block.level <= 3 ? "bold" : undefined}
              underline={block.level === 1}
              italic={block.level >= 3}
            >
              {`${"#".repeat(block.level)} `}
              {drawInline(block.content)}
            </Text>
          );
        case "item": {
          const ordered = /\d/.test(block.marker);
          const marker = ordered ? block.marker : "•";
          return (
            <Box marginLeft={block.indent}>
              <Box width={marker.length + 1} flexShrink={0}>
                <Text color={ordered ? palette.number : palette.bullet}>
                  {marker}
                </Text>
              </Box>
              <Box flexShrink={1}>
                <Text>{drawInline(block.content)}</Text>
              </Box>
            </Box>
          );
        }
        case "paragraph":
          return (
            <Box marginLeft={block.indent}>
              <Text>{drawInline(block.content)}</Text>
            </Box>
          );
        case "quote":
          return (
            <Box>
              <Box width={2} flexShrink={0}>
                <Text color={palette.quote}>{">"}</Text>
              </Box>
              <Box flexShrink={1}>
                <Text color={palette.quote}>{drawInline(block.content)}</Text>
              </Box>
            </Box>
          );
        case "rule":
          return <Text>———</Text>;
      }
    };

    const drawProse = (text: string) => {
      const groups = parseProse(text);

      if (groups === undefined) {
        return <Markdown text={text} />;
      }

      return groups.map((blocks) => (
        <Box flexDirection="column">{blocks.map(drawBlock)}</Box>
      ));
    };

    const drawTable = (text: string) => {
      const table = parseTable(text, available);

      if (table === undefined) {
        return <Markdown text={text} />;
      }

      const drawRow = (
        cells: readonly Inline[][],
        style: { color?: string; weight?: "bold" },
      ) => (
        <Box columnGap={COLUMN_GAP}>
          {table.columns.map(({ width, isRight }, index) => (
            <Box
              width={width}
              flexShrink={0}
              justifyContent={isRight ? "flex-end" : "flex-start"}
            >
              <Text {...style}>{drawInline(cells[index]!)}</Text>
            </Box>
          ))}
        </Box>
      );
      const drawRule = (character: string) => (
        <Text dimColor>
          {table.columns
            .map(({ width }) => character.repeat(width))
            .join(" ".repeat(COLUMN_GAP))}
        </Text>
      );

      return (
        <Box flexDirection="column">
          {drawRow(table.header, {
            color: palette.tableHeader,
            weight: "bold",
          })}
          {drawRule("━")}
          {table.rows.map((row, index) => (
            <Box flexDirection="column">
              {index > 0 ? drawRule("─") : null}
              {drawRow(row, {})}
            </Box>
          ))}
        </Box>
      );
    };

    return (
      <Box marginTop={spaceAbove}>
        <Box width={leftMargin} flexShrink={0}>
          <Text dimColor>
            {e.props.isFirstOfReply && leftMargin >= 2 ? "•" : ""}
          </Text>
        </Box>
        <Box flexDirection="column" flexGrow={1} flexShrink={1} gap={1}>
          {segments.map(({ kind, text }) => {
            switch (kind) {
              case "prose":
                return drawProse(text);
              case "table":
                return drawTable(text);
              case "engine":
                return <Markdown text={text} />;
            }
          })}
        </Box>
      </Box>
    );
  });
};
