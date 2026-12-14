## Why

On a laptop install, an agent session's summary failed to load: ClickHouse refused the summary query with `MEMORY_LIMIT_EXCEEDED` (would use 960 MiB, cap 954 MiB). The cap is server-wide, ClickHouse holds about 280 MB idle, and a session page reads its summary, commands and process tree in parallel, so on a host with 6 million events the page's reads together went past the 1 GB cap. A reload loaded it, but the page reports any such failure as a summary that "could not be read".

## What changes

- The laptop ClickHouse caps itself at 1.5 GB instead of 1 GB, under a container limit of 1,792 MB instead of 1,280 MB. Queries get about 1.2 GB on top of what ClickHouse holds idle, up from about 700 MB.
- The installer warns below 3.5 GB of Docker engine memory instead of 3 GB, and the laptop guide says so.
- An existing laptop install picks the settings up on its next `rawtrail-laptop install`: the config's digest label recreates the ClickHouse container.

## Impact

- `docker-compose.laptop.yml`, `packaging/laptop/clickhouse-laptop.xml`, `scripts/laptop/rawtrail-laptop`, `docs/watch-your-agent.md`, `test/arch/laptop_test.go`.
- Spec: "The laptop stack is sized for a laptop" in `release-packaging`.
