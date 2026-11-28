## 1. Agent

- [x] 1.1 Expose the enrollment time the agent keeps, and stamp each policy forwarded to the extension with it.

## 2. Extension

- [x] 2.1 Order the credential guard policy, the watched-path set and the application control snapshot within one enrollment, and let another enrollment's document replace the stored one.

## 3. Packaging

- [x] 3.1 Remove the extension's stored policies on uninstall, with the app.

## 4. Tests

- [x] 4.1 Go: each policy stamped to the nanosecond with its other members unchanged; none stamped without an enrollment time; the provider's enrollment time from the enroll reply and after a restart.
- [x] 4.2 Swift: the rule within and across enrollments; a new server's default replacing an old server's changed credential guard policy and watched-path set; an application control snapshot from another enrollment replacing the active one.

## 5. Verify

- [x] 5.1 On edr-dev, with a protect policy from one server stored, enroll with another whose policy is the default, and confirm the extension takes the new policy and a credential read is reported in detect mode.
