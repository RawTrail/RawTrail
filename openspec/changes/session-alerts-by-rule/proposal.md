## Why

A session's alerts could only be reached through its Timeline (#1572), which does not work for a busy session. One dogfood session raised 1,772 `suspicious_exec` alerts and 2 `agent_credential_read` alerts:

- The Timeline shows alerts only as badges on commands, 50 commands a page, so an alert further down is out of sight until "Load more" has been pressed enough times.
- Only the 1,000 most recent alerts are read for the badges, so the rest are badged nowhere.
- The Alerts page has no host or session filter, although `GET /api/alerts` takes both.

The two credential reads were buried with no way to reach them.

## What changes

- **Server:** the session summary's alert totals gain `by_rule`. Each rule gets its count, title, highest severity, and first and latest times, rarest first, then most severe, from one grouped query over the same two indexed reads as the severity counts.
- **Server:** the session commands read takes `?process=<id>` and returns the one command that started that process, whole. A 404 means no command did, and a 400 means the id is invalid.
- **Summary:** its Alerts section lists the rules. Opening one reads its latest 50 alerts, each linking to the alert page and to the Timeline opened on its command. A rule with more alerts links to all of them in the Alerts page.
- **Timeline:** `?view=commands&process=<id>` lists that one command, with a notice and "Show every command".
- **Alerts page:** it takes `host_id`, `agent_session`, `rule_id` and `status` from its link, says what it is scoped to, and offers every alert.

## Impact

- **Server:** `server/detection/api/types.go` (`AlertRuleCount`), `server/detection/internal/mysql/agent_sessions.go`, `server/detection/internal/operator/agent_session_summary.go` and `agent_sessions_handler.go`.
- **Console:** `ui/src/components/Sessions/SessionAlertRules.tsx` (new), `SessionSummary.tsx`, `SessionView.tsx`, `sessionPath.ts`, `ui/src/components/AlertList.tsx`, `ui/src/api.ts`, `ui/src/types.ts`.
