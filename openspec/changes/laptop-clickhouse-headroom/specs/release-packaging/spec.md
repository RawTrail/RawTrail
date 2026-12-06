## MODIFIED Requirements

### Requirement: The laptop stack is sized for a laptop

The laptop profile SHALL cap ClickHouse's memory near 1.5 GB with ClickHouse's own setting, under a container limit above it, and SHALL keep events and process graphs for 7 days alike.

#### Scenario: ClickHouse refuses a query before the kernel kills it

- **GIVEN** the laptop compose profile and the ClickHouse config it mounts
- **WHEN** the memory settings are read
- **THEN** ClickHouse's own cap is at least 1.5 GB and at most 1.6 GB, and below the container's memory limit

#### Scenario: Events and process graphs expire together after a week

- **GIVEN** the laptop compose profile
- **WHEN** the server's retention settings are read
- **THEN** both `EDR_EVENT_RETENTION_DAYS` and `EDR_RETENTION_DAYS` are 7
