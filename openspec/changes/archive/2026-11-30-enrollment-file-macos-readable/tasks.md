## 1. Agent

- [x] 1.1 Write `enrolled_at` and `expires_at` as whole-second dates, and `enrolled_locally_at` as an integer of Unix nanoseconds.
- [x] 1.2 Load `enrolled_locally_at` from an integer, and from a date with nanoseconds as v0.10.0-rc.1 wrote it.
- [x] 1.3 Rewrite a file in the rc.1 form in the current format when the agent starts.
- [x] 1.4 Test the file with `plutil` where it exists, and the rc.1 form loading to the nanosecond.

## 2. QA

- [ ] 2.1 On edr-qa, upgrade from rc.1 and confirm `plutil -p /var/db/rawtrail/enrolled.plist` reads the file and policies keep the same stamp.
