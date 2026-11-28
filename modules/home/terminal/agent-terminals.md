# Agent Terminals

Inside herdr-core (`HC_TERMINAL_ID` is set) or Rex (`REX_BLOCK` is set), run
each job, server, or agent program you start that would otherwise run in the
background or take more than a minute or two in its own terminal the user can
watch, never in your shell's background; a watcher that wakes you is the
exception, and your harness's built-in subagents are not agent programs. Load
the `agent-terminals` skill before starting one.

Never type or send keys into an agent you started, answer its permission, trust,
sign-in, or update prompts, or launch it in a way that skips them; tell the user
what it asks.
