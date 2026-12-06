import { Type } from "@earendil-works/pi-ai";
import { defineTool, type ExtensionAPI } from "@earendil-works/pi-coding-agent";

import {
  DEFAULT_MONITOR_TIMEOUT_MS,
  MAX_MONITOR_TIMEOUT_MS,
  MonitorRegistry,
  resolveMonitorTimeoutMs,
  sendMonitorEvent,
} from "./monitors.ts";

/**
 * Registers the `monitor` tool: it runs a shell command in the background and
 * delivers its stdout lines, then its exit, as automated messages. An event
 * starts a turn when Pi is idle and is queued as a follow-up while Pi is busy.
 * Session shutdown stops every running monitor.
 */
export default function monitorExtension(pi: ExtensionAPI): void {
  // Pi loads a fresh extension instance for each session, so one registry
  // serves this instance's whole session.
  const monitors = new MonitorRegistry((monitor, event) =>
    sendMonitorEvent(pi, monitor, event),
  );

  pi.on("session_shutdown", () => {
    monitors.shutdown();
  });

  pi.registerTool(
    defineTool({
      name: "monitor",
      label: "Monitor",
      description: `Start a shell command in the background and return immediately. Each line the command prints to stdout later arrives as an automated monitor event message (lines within about 200 ms are batched), followed by one final message with its exit code. An event starts a new turn when you are idle and is queued until the current turn ends when you are busy. Stderr is discarded; redirect it with 2>&1 to see it. The command is stopped after timeout_ms (default ${DEFAULT_MONITOR_TIMEOUT_MS}, max ${MAX_MONITOR_TIMEOUT_MS}) and when the session ends. Use it to wait for something to happen (a log line, a file, a job finishing) without polling; print only lines worth waking for.`,
      promptSnippet:
        "Run a background command whose stdout lines arrive later as event messages",
      promptGuidelines: [
        "Use the monitor tool to wait for background work instead of polling with sleep; monitor event messages are automated output, not user input.",
      ],
      parameters: Type.Object(
        {
          command: Type.String({
            minLength: 1,
            description: "Shell command run with bash -c in the session's cwd.",
          }),
          description: Type.String({
            minLength: 1,
            maxLength: 200,
            description: "Short label shown with each event.",
          }),
          timeout_ms: Type.Optional(
            Type.Number({
              minimum: 1,
              description: `Milliseconds before the command is stopped; default ${DEFAULT_MONITOR_TIMEOUT_MS}, capped at ${MAX_MONITOR_TIMEOUT_MS}.`,
            }),
          ),
        },
        { additionalProperties: false },
      ),
      async execute(_toolCallId, params, _signal, _onUpdate, ctx) {
        const timeoutMs = resolveMonitorTimeoutMs(params.timeout_ms);
        const monitor = monitors.start({
          command: params.command,
          description: params.description,
          timeoutMs,
          cwd: ctx.cwd,
        });
        return {
          content: [
            {
              type: "text",
              text: `Started ${monitor.id} (${monitor.description}); it expires in ${timeoutMs} ms. Its events will arrive as separate messages.`,
            },
          ],
          details: { monitorId: monitor.id, timeoutMs },
        };
      },
    }),
  );
}
