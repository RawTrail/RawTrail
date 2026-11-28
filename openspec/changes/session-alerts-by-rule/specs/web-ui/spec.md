## ADDED Requirements

### Requirement: The Summary lists a session's alerts by rule

The session Summary SHALL list the session's alerts by rule from the server's counts, rarest first, each with its count, highest severity and span, opening to its latest alerts, each linking to the alert and to the command that raised it in the Timeline. The Alerts page SHALL take a host, session and rule scope from its link.

#### Scenario: A session's alerts are listed by rule

- **GIVEN** a session with 1,772 alerts of one rule and 2 critical alerts of another
- **WHEN** the operator opens its Summary
- **THEN** the rule with 2 alerts is listed first, with its count and a critical badge, without scrolling or loading more
- **AND** the other rule is listed after it with 1,772

#### Scenario: An alert opens the command that raised it

- **GIVEN** a rule's row in the Summary
- **WHEN** the operator opens it
- **THEN** its latest alerts are listed, each linking to its alert and to the Timeline opened on the command that started its process
- **AND** the Timeline opened that way lists that one command, wherever it is in the session, until the operator asks for every command
- **AND** a rule with more alerts than are listed links to all of them in the Alerts page

#### Scenario: The Alerts page takes a session scope from its link

- **GIVEN** a link to the Alerts page naming a host, a session, a rule and every status
- **WHEN** the operator follows it
- **THEN** the page lists only those alerts, says what it is scoped to, and offers every alert
