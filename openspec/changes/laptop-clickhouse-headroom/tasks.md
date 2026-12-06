## 1. Stack

- [x] 1.1 Raise the laptop ClickHouse's own cap to 1.5 GB and its container limit to 1,792 MB.
- [x] 1.2 Raise the installer's engine-memory warning to 3.5 GB and update the laptop guide.
- [x] 1.3 Pin the cap's range and its margin under the container limit in `test/arch/laptop_test.go`.

## 2. QA

- [ ] 2.1 Apply the settings to a running laptop stack and confirm ClickHouse reports the new cap and the session page loads its summary.
