## Why

A Mac that moved to another RawTrail server kept enforcing the previous server's credential guard policy (#1596). The extension orders a pushed policy by its epoch, the policy's update time on the server that sent it, and then its version. That order is only meaningful within one server's database:

- A policy an operator changed on the old server always outranks the new server's untouched default, which goes out at epoch 1, version 0.
- So the extension refused the new server's policy, and the console showed a mode the Mac did not enforce.
- In protect-on-old and detect-on-new, an agent's credential read was refused with no alert on the server being watched.

The watched-path set and the application control snapshot use the same ordering. `uninstall.sh` left the extension's stored policies behind, so a reinstall started on them too.

## What changes

- **Agent:** stamps each application control, watched-path and credential guard document it forwards with `enrollment`, the time of its current enrollment in Unix nanoseconds, kept in `enrolled.plist`.
  - The stamp is added as the document is sent, so a copy the receiver holds to replay to a late extension keeps the enrollment it arrived under.
  - An agent whose state file has no enrollment time forwards the document unstamped.
- **Extension:** orders a document by epoch and version only against one with the same stamp (`PushScope`, beside `PushOrder`).
  - One from a later enrollment replaces the stored one.
  - One from an earlier enrollment is refused, so a copy delayed or replayed from before the Mac enrolled again cannot roll the new server's policy back.
  - One with no stamp is ordered as before.
  - Enrollment times only move forward, since each is the server's time at that enrollment. Two servers' clocks can disagree: a Mac moving to a server whose clock runs behind by more than the time since its last enrollment would still refuse that server's policy until the next change there.
  - The enrollment changes when the agent enrolls with another server, or again with the same server after its database was replaced.
  - Re-enrolling with the same server makes the next push win, and that push is the server's current policy.
- **Uninstall:** `uninstall.sh` removes `/var/db/io.rawtrail`, the extension's stored policies, together with the app once the extensions are gone.
- **Not changed:** the network containment state. Letting another enrollment replace it would let anything that can re-enroll a contained Mac release it, which needs its own review.

## Impact

- **Agent:** `agent/commander/enrollmentstamp.go` (new), `agent/enrollment/enrollment.go` (`EnrolledAt`), `agent/cmd/rawtrail-agent/main.go`.
- **Extension:** `extension/edr/shared/PushOrder.swift`, `extension/edr/extension/CredentialGuard.swift`, `WatchedPaths.swift`, `ApplicationControlStore.swift`.
- **Packaging:** `packaging/pkg/uninstall.sh`.
- **Wire and compatibility:** no server change. `enrollment` is a new member an older extension ignores, and a newer extension orders an older agent's unstamped documents as before.
