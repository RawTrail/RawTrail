## MODIFIED Requirements

### Requirement: Sessions list token total

`GET /api/agent-sessions` SHALL give each row the input, cache-write and output tokens of the session's messages as `tokens`, and their cache-read tokens apart as `cache_read_tokens`, counted as the session summary's `usage` counts them, and SHALL leave both out for a session that sent no usage. When the event archive cannot be read, or does not answer within a few seconds, the list SHALL still be served, without them.

#### Scenario: A session's total agrees with its header

- **GIVEN** sessions on two hosts whose messages include re-sent messages, copies a fork made of another session's, and lines naming a session that does not hold them
- **WHEN** the tokens of a page of sessions are read
- **THEN** each session's tokens equal its summary's input, cache-write and output tokens, its cache reads its summary's cache reads, and a session with no messages has neither

#### Scenario: Each session is listed with its tokens

- **GIVEN** a session that sent usage and one that sent none
- **WHEN** the sessions list is read
- **THEN** the first carries its tokens and the second none
- **AND** when the event archive fails, or stalls, both are listed without tokens, well inside the server's write timeout

#### Scenario: Cache reads are listed apart from the total

- **GIVEN** a session one of whose messages read 5,000 tokens from the prompt cache, most of what its messages read
- **WHEN** the sessions list is read
- **THEN** its `tokens` count only its input, cache-write and output tokens, and its `cache_read_tokens` the 5,000
