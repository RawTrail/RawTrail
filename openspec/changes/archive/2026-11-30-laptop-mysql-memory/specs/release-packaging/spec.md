## MODIFIED Requirements

### Requirement: MySQL's buffer pool is sized for the session views

The quickstart stack SHALL start MySQL with a 1 GB InnoDB buffer pool unless `EDR_MYSQL_BUFFER_POOL_SIZE` in `.env` names another size. The laptop stack SHALL start MySQL with a 256 MB buffer pool, in-memory temporary tables capped at 64 MB and two glibc malloc arenas, under a container memory limit at least 512 MB above the pool.

#### Scenario: The quickstart buffer pool defaults to 1 GB and follows .env

- **GIVEN** the quickstart compose profile
- **WHEN** MySQL's command line is read
- **THEN** its buffer pool size is `EDR_MYSQL_BUFFER_POOL_SIZE` when set and 1 GB otherwise

#### Scenario: The laptop buffer pool fits under its container limit

- **GIVEN** the laptop compose profile
- **WHEN** MySQL's command line, environment and memory limit are read
- **THEN** its buffer pool is 256 MB, `temptable_max_ram` is 64 MB and `MALLOC_ARENA_MAX` is 2
- **AND** the container limit is at least 512 MB above the buffer pool
