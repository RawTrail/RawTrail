## MODIFIED Requirements

### Requirement: Agent session header usage

The agent session header SHALL say what the session's messages used, from its totals: the models, the tokens with cache reads apart, and each permission mode the agent ran in with how many replies and over how long. Bypass permissions SHALL be flagged. A session that recorded no message's usage SHALL show no usage line. A session whose transcript starts well before its first process SHALL say when each began.

#### Scenario: The header says what the session's messages used

- **GIVEN** a session whose messages ran on one model, partly in bypass permissions mode
- **WHEN** the operator opens it
- **THEN** the header names the model, its tokens, and each mode with its replies and span, bypass permissions flagged

#### Scenario: Cache reads are shown apart from the tokens

- **GIVEN** a session whose messages read 48,000 tokens from the prompt cache and used 2,040 others
- **WHEN** the operator opens it
- **THEN** the header's total reads 2k tokens, split into input, cache write and output
- **AND** the 48k cache reads are named on their own as the context re-read on each reply, not counted in the total

#### Scenario: A transcript older than the agent says when recording began

- **GIVEN** a session whose transcript records messages eleven days before its first recorded process, as when the agent was installed while the session was running
- **WHEN** the operator opens it
- **THEN** the header says activity was recorded since its first process and prompts and usage since its transcript's first message
- **AND** a session whose first prompt came a few minutes before its first process says nothing of the kind

### Requirement: Sessions list tokens

The Agent sessions page SHALL list each session's input, cache-write and output tokens compactly, with the exact count in the cell's title, its cache reads named apart there, and leave the cell empty when the server gives none.

#### Scenario: A session lists its tokens

- **GIVEN** a session that used 1,234,567 tokens
- **WHEN** the operator opens the Agent sessions page
- **THEN** its Tokens cell reads 1.2M, and its title gives the exact count

#### Scenario: Cache reads are named apart on hover

- **GIVEN** a session that used 2,000,000 tokens and read 1,212,000,000 more from the prompt cache
- **WHEN** the operator opens the Agent sessions page
- **THEN** its Tokens cell reads 2M, and its title gives the 2,000,000 tokens plus the 1,212,000,000 cache reads, named as the context re-read on each reply
