## Why

A long Claude Code session showed a token total that read as wrong (#1578). On a laptop install, one session listed 1,223M tokens while its views showed a couple of hours of activity, for two reasons:

- **Cache reads dominated the total.** Each message's cache read is the whole cached context so far, so the total counted the same context again on every reply. In that session they were 1,212M of the 1,223M (99%).
- **The transcript predated the agent.** The agent reads a transcript from its start, but processes, files and network are recorded only from its install. The token total covered 11 days, the Timeline a few hours, and nothing said so.

## What changes

- **Server:** the sessions list's `tokens` counts input, cache-write and output tokens. A new `cache_read_tokens` carries the cache reads, read in the same query.
- **Session header:** the total is input, cache write and output, split as such. The cache reads are named on their own as the context re-read on each reply.
- **Sessions list:** the Tokens cell shows the total without cache reads, and its title names them apart.
- **Share card:** its token figure uses the same total.
- **Recording note:** a session whose transcript starts more than 10 minutes before its first recorded process says "Activity recorded since <first process>; prompts and usage since <first message>". The note compares the session's own two clocks, not the host's enrollment time, which every re-enrollment resets.

## Impact

- **Server:** `server/visibility/api` (`SessionTokens`), `server/visibility/internal/clickhouse/usage.go`, `server/visibility/testkit/mem_archive.go`, `server/detection/api/types.go`, `server/detection/internal/mysql/agent_sessions.go`.
- **Console:** `ui/src/components/Sessions/` (`sessionUsage.ts`, `SessionView.tsx`, `SessionList.tsx`), `ui/src/types.ts`.
- **API behavior change:** `tokens` on `GET /api/agent-sessions` no longer includes cache reads. A client that wants the old figure adds `cache_read_tokens`.
