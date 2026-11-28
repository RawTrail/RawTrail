## 1. Server

- [x] 1.1 Count a session's alerts by rule with their highest severity and span, rarest first, in the summary's alert totals.
- [x] 1.2 Read the command that started a process with `?process=` on the session commands route.

## 2. Console

- [x] 2.1 List the rules in the Summary's Alerts section, each opening to its latest alerts with links to the alert and its command.
- [x] 2.2 Open the Timeline on one command from `?process=`, with a way back to every command.
- [x] 2.3 Scope the Alerts page from its link.

## 3. Tests

- [x] 3.1 MySQL integration: counts by rule, order, highest severity and span; the existing counts still exclude monitor records and other sessions.
- [x] 3.2 Handler: `?process=` for a root and a launched process, a process no command started, and invalid ids.
- [x] 3.3 vitest: the rule list's order, counts and badges; opening a rule and its links; the overflow link and a failed read; the Timeline's process link and Show every command; the Alerts page's scope.
