## 1. Stack

- [x] 1.1 Start the laptop MySQL with a 256 MB buffer pool, temporary tables capped at 64 MB in memory and two malloc arenas.
- [x] 1.2 Pin the three settings and the limit's margin in `test/arch/laptop_test.go`.

## 2. QA

- [x] 2.1 Stress test in a throwaway MySQL with the laptop's limit: the old settings are killed, the new ones stay under 600 MB.
- [x] 2.2 A laptop stack with these settings serves a fake-agent load without a MySQL restart.
