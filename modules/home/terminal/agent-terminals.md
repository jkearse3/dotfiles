# Agent Terminals

Inside a terminal multiplexer, herdr-core (`HC_TERMINAL_ID` is set) or Rex
(`REX_BLOCK` is set), run every job, server, or agent program you start that
would otherwise run in the background or take more than a minute or two in its
own terminal the user can watch, never in your own shell's background. A watcher
that wakes you is the exception, and your harness's built-in subagents are not
agent programs. Outside both multiplexers, do this only when the user asks. Load
the `agent-terminals` skill before starting one.

Never type or send keys into an agent you started, never answer its permission,
trust, sign-in, or update prompts, and never launch it in a way that skips them;
tell the user what it asks. Learn when what you started finishes without the
user telling you, and clean it up once you have what you need.
