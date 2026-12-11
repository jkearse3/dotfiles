import { spawn, type ChildProcess } from "node:child_process";

import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";

/** How long a monitor runs when the caller gives no `timeout_ms`. */
export const DEFAULT_MONITOR_TIMEOUT_MS = 300_000;
/** Longest `timeout_ms` a monitor accepts; larger values are capped to it. */
export const MAX_MONITOR_TIMEOUT_MS = 1_800_000;
/** Stdout lines arriving within this window of the first are sent as one event. */
export const EVENT_BATCH_WINDOW_MS = 200;
/**
 * Longest output an event carries, counting its joined stdout lines but not its
 * header or truncation note, so a flooding command cannot fill the model's
 * context; longer output is cut there and says how much was dropped.
 */
export const MAX_EVENT_TEXT_LENGTH = 16_000;
/** Grace period between SIGTERM and SIGKILL when a monitor is stopped. */
const KILL_GRACE_MS = 2_000;

/**
 * One delivery from a monitor: a batch of stdout lines, or the single final
 * event when the command exits or its timeout expires.
 */
export type MonitorEvent =
  | { kind: "output"; lines: string[] }
  | { kind: "exit"; exitCode: number | null; signal: NodeJS.Signals | null }
  | { kind: "expired"; timeoutMs: number };

/** A monitor's identity, repeated in every event it delivers. */
export interface MonitorIdentity {
  id: string;
  description: string;
  command: string;
}

/** What the tool asks for: the command to run and when to give up on it. */
export interface MonitorRequest {
  command: string;
  description: string;
  timeoutMs: number;
  cwd: string;
}

/** Custom message type of every monitor event in the session. */
export const MONITOR_EVENT_MESSAGE_TYPE = "monitor-event";

/** Details stored with each monitor event message. */
export interface MonitorEventDetails {
  monitorId: string;
  description: string;
  command: string;
  event: MonitorEvent;
}

/**
 * Sends a monitor event into the session as a displayed custom message. It
 * starts a turn when Pi is idle and is queued as a follow-up, delivered once
 * the current run has no more tool calls, while Pi is busy.
 */
export function sendMonitorEvent(
  pi: Pick<ExtensionAPI, "sendMessage">,
  monitor: MonitorIdentity,
  event: MonitorEvent,
): void {
  pi.sendMessage<MonitorEventDetails>(
    {
      customType: MONITOR_EVENT_MESSAGE_TYPE,
      content: formatMonitorEvent(monitor, event),
      display: true,
      details: {
        monitorId: monitor.id,
        description: monitor.description,
        command: monitor.command,
        event,
      },
    },
    { triggerTurn: true, deliverAs: "followUp" },
  );
}

/** Clamps a caller's `timeout_ms` to (0, MAX], defaulting when absent. */
export function resolveMonitorTimeoutMs(timeoutMs: number | undefined): number {
  if (timeoutMs === undefined) return DEFAULT_MONITOR_TIMEOUT_MS;
  return Math.min(Math.max(1, Math.floor(timeoutMs)), MAX_MONITOR_TIMEOUT_MS);
}

/**
 * Formats an event as message text that cannot be mistaken for user input:
 * every message starts with a header naming it an automated monitor event.
 */
export function formatMonitorEvent(
  monitor: MonitorIdentity,
  event: MonitorEvent,
): string {
  const header = `[Automated monitor event, not user input] Monitor ${monitor.id}: ${monitor.description}`;
  switch (event.kind) {
    case "output":
      return `${header}\n${boundEventText(event.lines)}`;
    case "exit":
      return `${header}\nThe monitored command ended: ${
        event.signal === null
          ? `exit code ${event.exitCode}`
          : `killed by ${event.signal}`
      }. No further events will arrive from this monitor.`;
    case "expired":
      return `${header}\nThe monitor expired after ${event.timeoutMs} ms and its command was stopped. No further events will arrive from this monitor.`;
  }
}

function boundEventText(lines: string[]): string {
  const text = lines.join("\n");
  if (text.length <= MAX_EVENT_TEXT_LENGTH) return text;
  const omitted = text.length - MAX_EVENT_TEXT_LENGTH;
  return `${text.slice(0, MAX_EVENT_TEXT_LENGTH)}\n[Output truncated: ${omitted} more characters omitted]`;
}

/** Receives each event a monitor delivers. */
export type MonitorEventSink = (
  monitor: MonitorIdentity,
  event: MonitorEvent,
) => void;

/**
 * Runs monitored commands for one Pi session and hands each event to
 * `deliver`. A monitor's stdout lines are batched by `batchWindowMs`; stderr is
 * discarded. Each monitor delivers exactly one final event (exit or expired)
 * after its last output batch, unless the registry is shut down first, in which
 * case it delivers nothing more.
 */
export class MonitorRegistry {
  private readonly running = new Map<string, RunningMonitor>();
  private readonly deliver: MonitorEventSink;
  private readonly batchWindowMs: number;
  private nextId = 1;
  private isShutDown = false;

  constructor(
    deliver: MonitorEventSink,
    batchWindowMs = EVENT_BATCH_WINDOW_MS,
  ) {
    this.deliver = deliver;
    this.batchWindowMs = batchWindowMs;
  }

  /** Starts a monitor in the background and returns its identity at once. */
  start(request: MonitorRequest): MonitorIdentity {
    if (this.isShutDown)
      throw new Error("monitor: the session's monitors are shut down");
    const identity: MonitorIdentity = {
      id: `monitor-${this.nextId++}`,
      description: request.description,
      command: request.command,
    };
    const monitor = new RunningMonitor(
      identity,
      request,
      this.batchWindowMs,
      (event) => {
        if (!this.isShutDown) this.deliver(identity, event);
      },
      () => this.running.delete(identity.id),
    );
    this.running.set(identity.id, monitor);
    return identity;
  }

  /** Number of monitors whose command has not yet been reaped. */
  get runningCount(): number {
    return this.running.size;
  }

  /** Stops every running monitor without delivering further events. */
  shutdown(): void {
    this.isShutDown = true;
    for (const monitor of this.running.values()) monitor.stop();
  }
}

class RunningMonitor {
  private readonly child: ChildProcess;
  private readonly timeout: NodeJS.Timeout;
  private readonly batchWindowMs: number;
  private readonly emit: (event: MonitorEvent) => void;
  private pendingLines: string[] = [];
  private partialLine = "";
  private batchTimer: NodeJS.Timeout | undefined;
  private hasExpired = false;
  private isClosed = false;

  constructor(
    identity: MonitorIdentity,
    request: MonitorRequest,
    batchWindowMs: number,
    emit: (event: MonitorEvent) => void,
    onClosed: () => void,
  ) {
    this.batchWindowMs = batchWindowMs;
    this.emit = emit;
    // Its own process group, so stopping it also stops the command's children.
    this.child = spawn("bash", ["-c", request.command], {
      cwd: request.cwd,
      detached: process.platform !== "win32",
      stdio: ["ignore", "pipe", "ignore"],
    });
    this.child.stdout?.setEncoding("utf8");
    this.child.stdout?.on("data", (chunk: string) => this.receive(chunk));
    this.timeout = setTimeout(() => {
      this.hasExpired = true;
      this.stop();
    }, request.timeoutMs);
    this.child.on("error", (error) => {
      this.partialLine += `monitor ${identity.id} could not run its command: ${error.message}`;
    });
    // `close` fires after stdout is drained, so the final event follows every line.
    // Bun passes `undefined` where Node passes `null` (a spawn failure has no
    // signal), so both values are normalized to keep the event's `null` contract.
    this.child.on("close", (exitCode, signal) => {
      this.isClosed = true;
      clearTimeout(this.timeout);
      if (this.partialLine) this.pendingLines.push(this.partialLine);
      this.partialLine = "";
      this.flush();
      this.emit(
        this.hasExpired
          ? { kind: "expired", timeoutMs: request.timeoutMs }
          : {
              kind: "exit",
              exitCode: exitCode ?? null,
              signal: signal ?? null,
            },
      );
      onClosed();
    });
  }

  /** Terminates the command's process group, escalating to SIGKILL. */
  stop(): void {
    clearTimeout(this.timeout);
    this.signal("SIGTERM");
    setTimeout(() => this.signal("SIGKILL"), KILL_GRACE_MS).unref();
  }

  private receive(chunk: string): void {
    const parts = (this.partialLine + chunk).split("\n");
    this.partialLine = parts.pop() ?? "";
    for (const line of parts) this.pendingLines.push(line.replace(/\r$/, ""));
    if (this.pendingLines.length && !this.batchTimer)
      this.batchTimer = setTimeout(() => this.flush(), this.batchWindowMs);
  }

  private flush(): void {
    clearTimeout(this.batchTimer);
    this.batchTimer = undefined;
    if (!this.pendingLines.length) return;
    const lines = this.pendingLines;
    this.pendingLines = [];
    this.emit({ kind: "output", lines });
  }

  private signal(signal: NodeJS.Signals): void {
    // The group may outlive its leader, so only a closed monitor is skipped.
    if (this.isClosed) return;
    try {
      if (process.platform !== "win32" && this.child.pid)
        process.kill(-this.child.pid, signal);
      else this.child.kill(signal);
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "ESRCH") throw error;
    }
  }
}
