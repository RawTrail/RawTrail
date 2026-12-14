## Why

On a laptop install, MySQL reaches its 1 GB container limit and the kernel kills `mysqld` (#1636). On the maintainer's Mac it restarted 5 times in 72 hours on v0.9.0 and again on v0.10.0-rc.3. The buffer pool held 512 MB and MySQL's own memory, outside the pool, took the rest: in-memory temporary tables (whose default cap is the whole 1 GB) and glibc arenas that fragment.

## What changes

- The laptop MySQL starts with a 256 MB buffer pool, `--temptable-max-ram=64M` and `MALLOC_ARENA_MAX=2`, under the same 1 GB limit.
- Measured in a throwaway MySQL with the laptop's limit under 14 concurrent temporary-table queries over 2 million rows: the old settings were killed at 1,011 MiB within 60 s; the new ones peaked at 599 MiB over 5 minutes. Each setting alone left it near the limit.
- An existing laptop install picks the settings up on its next `rawtrail-laptop install`.

## Impact

- `docker-compose.laptop.yml`; `test/arch/laptop_test.go`.
- Spec: "MySQL's buffer pool is sized for the session views" in `release-packaging`.
