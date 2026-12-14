## Why

A slash command passed to `claude -p` is meant to be recorded as the session's prompt (#1543), and the v0.10.0 release notes say so. On the v0.10.0-rc.2 agent with Claude Code 2.1.302 it was not: that version records the command as its `<command-name>` tags with the turn origin `sdk` and no prompt source, and no caveat entry, so neither the prompt path nor the caveat path took it. A plain `claude -p` prompt was still reported, because it carries the prompt source `sdk` too.

## What changes

- The agent reads a user turn with no origin and the turn origin `sdk` as a prompt passed on the command line, with `sdk` as its source. A slash command recorded that way reads as `/name args`.
- The meta entry holding the instructions the command expands to stays unreported, as does a subagent's turn.

## Impact

- `agent/agenttranscript`: the transcript line reads `turnOrigin`; `parsePrompt` accepts it.
- Spec: "Agent prompt capture" in `endpoint-event-collection` gains a scenario.
