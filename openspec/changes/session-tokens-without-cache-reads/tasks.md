## 1. Server

- [x] 1.1 Return each session's cache reads apart from its input, cache-write and output tokens from the event archive (ClickHouse and the in-memory archive).
- [x] 1.2 Carry them on the sessions list as `tokens` and `cache_read_tokens`.

## 2. Console

- [x] 2.1 Header: total without cache reads, split into input, cache write and output, and the cache reads named apart.
- [x] 2.2 Sessions list: the cell's figure without cache reads, and the cache reads in its title.
- [x] 2.3 Say when recording began for a session whose transcript starts more than 10 minutes before its first process.

## 3. Tests

- [x] 3.1 ClickHouse: the property test that each session's listed figures agree with its totals, now per figure; the owner-only test's exact split.
- [x] 3.2 Sessions list integration: a session where one message's cache read is most of its tokens lists them apart.
- [x] 3.3 vitest: the usage line's split, the header, the list's title, the recording note shown and not shown, and the share card's figure.
