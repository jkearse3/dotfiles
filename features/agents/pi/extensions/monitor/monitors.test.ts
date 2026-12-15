import assert from "node:assert/strict";
import { existsSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import test from "node:test";

import {
  DEFAULT_MONITOR_TIMEOUT_MS,
  formatMonitorEvent,
  MAX_EVENT_TEXT_LENGTH,
  MAX_MONITOR_TIMEOUT_MS,
  MONITOR_EVENT_MESSAGE_TYPE,
  MonitorRegistry,
  resolveMonitorTimeoutMs,
  sendMonitorEvent,
  type MonitorEvent,
} from "./monitors.ts";

interface Recorder {
  events: MonitorEvent[];
  registry: MonitorRegistry;
  /** Resolves once a final (exit or expired) event has been delivered. */
  finished: Promise<void>;
}

function recordMonitor(batchWindowMs = 100): Recorder {
  const events: MonitorEvent[] = [];
  let resolveFinished!: () => void;
  const finished = new Promise<void>((resolve) => {
    resolveFinished = resolve;
  });
  const registry = new MonitorRegistry((_monitor, event) => {
    events.push(event);
    if (event.kind !== "output") resolveFinished();
  }, batchWindowMs);
  return { events, registry, finished };
}

function start(recorder: Recorder, command: string, timeoutMs = 10_000) {
  return recorder.registry.start({
    command,
    description: "test",
    timeoutMs,
    cwd: tmpdir(),
  });
}

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

test("monitor commands run in non-interactive zsh", async () => {
  const recorder = recordMonitor();
  start(recorder, 'print -r -- "$options[interactive]"');
  await recorder.finished;
  assert.deepEqual(recorder.events[0], { kind: "output", lines: ["off"] });
});

test("start returns before the command prints anything", async () => {
  const recorder = recordMonitor();
  const monitor = start(recorder, "sleep 0.3; echo fired");

  assert.equal(monitor.id, "monitor-1");
  assert.deepEqual(recorder.events, []);
  await recorder.finished;
  assert.deepEqual(recorder.events[0], { kind: "output", lines: ["fired"] });
});

test("events start a turn when idle and queue as follow-ups when busy", () => {
  const sent: unknown[][] = [];
  const monitor = { id: "monitor-1", description: "build", command: "make" };
  const event: MonitorEvent = { kind: "output", lines: ["done"] };

  sendMonitorEvent(
    { sendMessage: (...args) => void sent.push(args) },
    monitor,
    event,
  );

  assert.deepEqual(sent, [
    [
      {
        customType: MONITOR_EVENT_MESSAGE_TYPE,
        content:
          "[Automated monitor event, not user input] Monitor monitor-1: build\ndone",
        display: true,
        details: {
          monitorId: "monitor-1",
          description: "build",
          command: "make",
          event,
        },
      },
      { triggerTurn: true, deliverAs: "followUp" },
    ],
  ]);
});

test("lines printed together arrive as one batch before the exit code", async () => {
  const recorder = recordMonitor();
  start(
    recorder,
    "printf 'one\\ntwo\\n'; echo oops >&2; printf 'tail'; exit 3",
  );
  await recorder.finished;

  assert.deepEqual(recorder.events, [
    { kind: "output", lines: ["one", "two", "tail"] },
    { kind: "exit", exitCode: 3, signal: null },
  ]);
  assert.equal(recorder.registry.runningCount, 0);
});

test("a command that cannot start reports why, then exit code -2", async () => {
  const recorder = recordMonitor();
  const monitor = recorder.registry.start({
    command: "true",
    description: "test",
    timeoutMs: 10_000,
    cwd: path.join(tmpdir(), "monitor-test-missing-cwd"),
  });
  await recorder.finished;

  assert.equal(recorder.events.length, 2);
  const [output, exit] = recorder.events;
  assert.equal(output?.kind, "output");
  assert.match(
    output.kind === "output" ? output.lines.join("\n") : "",
    new RegExp(`^monitor ${monitor.id} could not run its command: .*ENOENT`),
  );
  assert.deepEqual(exit, { kind: "exit", exitCode: -2, signal: null });
});

test("lines further apart than the batch window arrive as separate events", async () => {
  const recorder = recordMonitor(50);
  start(recorder, "echo first; sleep 0.4; echo second");
  await recorder.finished;

  assert.deepEqual(recorder.events, [
    { kind: "output", lines: ["first"] },
    { kind: "output", lines: ["second"] },
    { kind: "exit", exitCode: 0, signal: null },
  ]);
});

test("an expired monitor stops its command group and reports the expiry", async () => {
  const dir = mkdtempSync(path.join(tmpdir(), "monitor-test-"));
  try {
    const marker = path.join(dir, "survived");
    const recorder = recordMonitor();
    // The marker would appear only if the backgrounded grandchild survived.
    start(recorder, `echo started; (sleep 1; touch '${marker}') & wait`, 300);
    await recorder.finished;

    assert.deepEqual(recorder.events, [
      { kind: "output", lines: ["started"] },
      { kind: "expired", timeoutMs: 300 },
    ]);
    await sleep(1_200);
    assert.equal(existsSync(marker), false);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("shutdown stops running monitors without delivering more events", async () => {
  const recorder = recordMonitor();
  start(recorder, "sleep 5; echo late");
  start(recorder, "sleep 5; echo late");
  assert.equal(recorder.registry.runningCount, 2);

  recorder.registry.shutdown();
  for (let waited = 0; recorder.registry.runningCount && waited < 3_000;)
    waited += await sleep(50).then(() => 50);

  assert.equal(recorder.registry.runningCount, 0);
  assert.deepEqual(recorder.events, []);
  assert.throws(() => start(recorder, "true"), /shut down/);
});

test("timeouts default, floor, and cap", () => {
  assert.equal(resolveMonitorTimeoutMs(undefined), DEFAULT_MONITOR_TIMEOUT_MS);
  assert.equal(resolveMonitorTimeoutMs(0), 1);
  assert.equal(resolveMonitorTimeoutMs(1_234.9), 1_234);
  assert.equal(resolveMonitorTimeoutMs(10_000_000), MAX_MONITOR_TIMEOUT_MS);
});

test("event text names itself automated and bounds flooding output", () => {
  const monitor = { id: "monitor-1", description: "build", command: "make" };

  const output = formatMonitorEvent(monitor, {
    kind: "output",
    lines: ["a", "b"],
  });
  assert.equal(
    output,
    "[Automated monitor event, not user input] Monitor monitor-1: build\na\nb",
  );
  assert.match(
    formatMonitorEvent(monitor, { kind: "exit", exitCode: 0, signal: null }),
    /^\[Automated monitor event, not user input\].*\n.*exit code 0\./,
  );
  assert.match(
    formatMonitorEvent(monitor, {
      kind: "exit",
      exitCode: null,
      signal: "SIGTERM",
    }),
    /killed by SIGTERM/,
  );
  assert.match(
    formatMonitorEvent(monitor, { kind: "expired", timeoutMs: 300 }),
    /expired after 300 ms/,
  );

  const flood = formatMonitorEvent(monitor, {
    kind: "output",
    lines: ["x".repeat(MAX_EVENT_TEXT_LENGTH + 10)],
  });
  assert.ok(flood.length < MAX_EVENT_TEXT_LENGTH + 200);
  assert.match(flood, /\[Output truncated: 10 more characters omitted\]$/);
});
