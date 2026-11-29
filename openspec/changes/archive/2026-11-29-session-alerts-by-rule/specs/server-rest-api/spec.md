## ADDED Requirements

### Requirement: A session's alerts are counted by rule

The agent session summary SHALL count the session's alerts, not monitor records, by rule as `alerts.by_rule`: each rule's count, title, highest severity, and the times of its first and latest alert, rarest rule first, then most severe. The counts SHALL be the server's, not bounded by how many alerts a client reads.

#### Scenario: A rule that fired twice is listed first

- **GIVEN** a session with six high `suspicious_exec` alerts and two `agent_credential_read` alerts, one medium and one critical
- **WHEN** its summary is read
- **THEN** `by_rule` lists `agent_credential_read` first with a count of 2 and severity critical, then `suspicious_exec` with 6
- **AND** each rule's first time is no later than its latest

### Requirement: A command can be read by a process it started

`GET /api/hosts/{host_id}/agent-sessions/{session_id}/commands?process=<id>` SHALL return the one command of the session that started that process, whole. It SHALL answer 404 when no command of the session did, and 400 for an id that is not a positive integer.

#### Scenario: An alert's process opens the command that started it

- **GIVEN** a session whose second command launched an app two levels below its root
- **WHEN** its commands are read with the app's process
- **THEN** the second command alone is returned, whole, with a total of 1
- **AND** a process no command started is not found, and an id of `x`, `0` or `-3` is refused
