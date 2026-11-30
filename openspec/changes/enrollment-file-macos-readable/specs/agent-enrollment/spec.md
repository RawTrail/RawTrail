## ADDED Requirements

### Requirement: The token file is a property list macOS can read

The agent SHALL write its token file as a property list that macOS's own parser reads, so `plutil` and `defaults` can read `host_id` from it. Every date SHALL be in whole seconds, and the enrollment time, kept to the nanosecond, SHALL be an integer of Unix nanoseconds. The agent SHALL also load an enrollment time written as a date with a fraction of a second.

#### Scenario: macOS reads the token file

- **GIVEN** an agent that enrolled at a time with a fraction of a second
- **WHEN** it persists the token file
- **THEN** `plutil` reads `host_id` and the enrollment time from the file
- **AND** the agent reads the enrollment time back to the nanosecond

#### Scenario: An enrollment time written as a date still loads

- **GIVEN** a token file whose enrollment time is a date with nanoseconds, as v0.10.0-rc.1 wrote it
- **WHEN** the agent loads the file
- **THEN** it reads the enrollment time to the nanosecond
