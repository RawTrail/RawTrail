## ADDED Requirements

### Requirement: The token file is a property list macOS can read

The agent SHALL write its token file as a property list that `plutil` reads. Every date SHALL be in whole seconds, and the enrollment time SHALL be an integer of Unix nanoseconds. The agent SHALL load an enrollment time written as a date with a fraction of a second, and SHALL rewrite such a file in the current format when it starts.

#### Scenario: macOS reads the token file

- **GIVEN** an agent that enrolled at a time with a fraction of a second
- **WHEN** it persists the token file
- **THEN** `plutil` reads `host_id` and the enrollment time from the file
- **AND** the agent reads the enrollment time back to the nanosecond

#### Scenario: An enrollment time written as a date still loads

- **GIVEN** a token file whose enrollment time is a date with nanoseconds, as v0.10.0-rc.1 wrote it
- **WHEN** the agent loads the file
- **THEN** it reads the enrollment time to the nanosecond

#### Scenario: A token file from v0.10.0-rc.1 is rewritten at startup

- **GIVEN** a token file as v0.10.0-rc.1 wrote it, with dates that carry nanoseconds
- **WHEN** the agent starts and loads it
- **THEN** the file on disk is rewritten so `plutil` reads it
- **AND** the enrollment time is unchanged, to the nanosecond
- **AND** a token file already in the current format is not rewritten
