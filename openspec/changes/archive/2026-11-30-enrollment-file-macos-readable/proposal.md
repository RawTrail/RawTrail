## Why

v0.10.0-rc.1 writes every date in `/var/db/rawtrail/enrolled.plist` with nanoseconds, so the enrollment time can stamp policies to the nanosecond (#1596). macOS's property list parser rejects a date with a fraction of a second, so `plutil` and `defaults` can no longer read the file. Found during RC QA on a SIP-on Mac: `plutil -p` failed on a fresh rc.1 enrollment. `scripts/qa/e3-network-partition.sh` and `scripts/qa/e4-uninstall.sh` read `host_id` with `plutil`, and so may an operator's MDM script.

## What changes

- **Agent:** writes `enrolled_at` and `expires_at` in whole seconds again, as before rc.1, and the enrollment time as an `<integer>` of Unix nanoseconds, a type macOS reads.
- **Agent:** still loads an enrollment time written as a date with nanoseconds, the form rc.1 wrote, so a Mac upgraded from rc.1 keeps stamping its policies without enrolling again.

## Impact

- Agent only (`agent/enrollment`). No server, extension or wire change.
- No released version wrote the date form: rc.1 is the only one.
