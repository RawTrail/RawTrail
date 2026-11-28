## ADDED Requirements

### Requirement: Forwarded policies carry the enrollment they arrived under

The agent SHALL add `enrollment`, the host's own clock at its current enrollment in Unix nanoseconds, to each application control, watched-path and credential guard document it forwards to the security extension, leaving the rest of the document as the server sent it. A copy held to replay to a late extension SHALL keep the enrollment it was sent with. An agent with no recorded enrollment time SHALL forward the document unstamped.

#### Scenario: Each policy is stamped with the enrollment

- **GIVEN** an agent enrolled at a known time
- **WHEN** it forwards a credential guard policy, a watched-path set and an application control snapshot
- **THEN** each reaches the extension with `enrollment` equal to that time to the nanosecond, and its other members unchanged
- **AND** an agent whose state file records no enrollment time forwards the document as it came
