import { atom, read, update } from "claude-code";
import type {
  EngineInterface,
  Register,
  SessionContextUsage,
} from "claude-code";

import type { StatuslineEffort, StatuslineLine } from "../types";

// The session's model, effort and context window fill, for example
// `claude-opus-5-5 · high │ 42% 84000/200000`, kept for the hint row to draw.
const line = atom(
  { plugin: "statusline", key: "line" } as const,
  null as StatuslineLine,
);

const effort = atom(
  { plugin: "statusline", key: "effort" } as const,
  null as StatuslineEffort,
);

export const register: Register = (on) => {
  on("session.start", async ($, e, next) => {
    const started = await next(e);
    await refreshLine($, (await $.session.usage()).context);
    return started;
  });

  // Refreshes the model after a `/model` switch, which lands between turns.
  on("turn.start", async ($, e, next) => {
    const turn = await next(e);
    await refreshLine($, (await $.session.usage()).context);
    return turn;
  });

  // The engine exposes effort only on a model request, so the line shows the
  // level sent from the main loop's first request on, and follows `/effort`
  // switches; before that it shows the configured level, marked unconfirmed.
  on("turn.step", async function* ($, e, next) {
    if (e.agentId === undefined) {
      const level = e.effort === undefined ? null : String(e.effort);
      if (level !== (await read($, effort))?.level) {
        await update($, effort, () => ({ level }));
        await refreshLine($, (await $.session.usage()).context);
      }
    }
    return yield* next(e);
  });

  on("session.measure", async ($, e, next) => {
    const measured = await next(e);
    await refreshLine($, e.context);
    return measured;
  });

  // A row of its own under the engine's hint row: a tail on that row is cut at
  // its end, and dropped entirely on a narrow terminal.
  on("ui.render", { component: "PromptHint" }, async ($, e, next) => {
    const hint = await next(e);
    const text = await read($, line);
    if (text === null) return hint;

    const { Box, Text } = $.ui.resolve(e);
    return (
      <Box flexDirection="column">
        {hint}
        <Text dimColor>{text}</Text>
      </Box>
    );
  });
};

async function refreshLine(
  $: EngineInterface,
  context: SessionContextUsage,
): Promise<void> {
  const sent = await read($, effort);
  const level = sent === null ? await configuredEffort($) : sent.level;
  const model = await $.session.model();
  const head = level === null ? model : `${model} · ${level}`;
  const text = `${head} │ ${contextFill(context)}`;
  await update($, line, () => text);
}

// The effort the settings ask for, `?`-marked because the model's own levels may
// lower it, or null when neither the environment nor the settings name a level.
async function configuredEffort($: EngineInterface): Promise<string | null> {
  const env = await $.env.get("CLAUDE_CODE_EFFORT_LEVEL");
  const level =
    env !== undefined && env !== "auto" && env !== "unset"
      ? env
      : await $.settings.read({ key: "effortLevel" });
  return typeof level === "string" || typeof level === "number"
    ? `${level}?`
    : null;
}

// `tokens` and `percent` stay absent until the live window's first response.
function contextFill(context: SessionContextUsage): string {
  if (context.tokens === undefined || context.percent === undefined)
    return "0%";
  return `${context.percent}% ${context.tokens}/${context.window}`;
}
