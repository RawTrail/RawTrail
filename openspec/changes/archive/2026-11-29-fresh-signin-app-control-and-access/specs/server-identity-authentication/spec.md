## MODIFIED Requirements

### Requirement: Reauthentication is required for destructive actions

The system SHALL require a fresh authentication event within the reauth window (default 30 minutes, break-glass sessions included) before a destructive action: a host command, enrollment revocation, dismissing a `critical` alert, a write to reachable addresses, rule content, detection tuning or application control, or a change to users, service accounts, or the sign-in or webhook settings. A stale session MUST get a typed error and an audit record. A service-account token is exempt.

#### Scenario: Fresh session executes a destructive action

- **GIVEN** an authenticated session whose last fresh auth event is within the reauth window
- **WHEN** the operator invokes a destructive action that the policy would otherwise allow
- **THEN** the server proceeds with the action

#### Scenario: Stale session is challenged before destructive action

- **GIVEN** an authenticated session whose last fresh auth event is older than the reauth window
- **WHEN** the operator invokes a destructive action
- **THEN** the server returns a typed `reauth_required` error with the action and the reauth path
- **AND** an audit row is recorded with decision `deny` and reason `reauth_required`
- **AND** the action is not performed

#### Scenario: Fleet-wide change needs a fresh session

- **GIVEN** an admin session whose last fresh auth event is older than the reauth window
- **WHEN** the operator changes rule content, detection tuning (exclusions, per-rule mode or watched paths) or the reachable-address set, or revokes a host's enrollment
- **THEN** the server returns a typed `reauth_required` error and does not make the change
- **AND** the console prompts the operator to confirm their identity and then retries the change

#### Scenario: Application control needs a fresh session

- **GIVEN** an admin session whose last fresh auth event is older than the reauth window
- **WHEN** the operator creates, edits, bulk-adds or deletes an application control rule, or creates, edits or deletes a policy
- **THEN** the server returns a typed `reauth_required` error and does not make the change, because an allow rule or a deleted block rule lifts a block on every host the policy covers
- **AND** after the operator signs in again through the identity provider, an Add rule, Edit rule or Paste many dialog that was saving is open again with its unsaved work and a notice, and nothing was saved until they save again
- **AND** reading application control needs no fresh session

#### Scenario: Access settings changes need a fresh session

- **GIVEN** an admin session whose last fresh auth event is older than the reauth window
- **WHEN** the operator changes a user's role or status, invites a user, creates, rotates or revokes a service account, saves the sign-in settings, or creates, edits or deletes a webhook
- **THEN** the server returns a typed `reauth_required` error and does not make the change, because each decides who can act or where alerts go
- **AND** opening the sign-in, webhook, user and service account pages, testing the sign-in connection and sending a test webhook still work without a fresh session
- **AND** the console asks the operator to confirm their identity, and a form being filled in is kept through an identity provider sign-in, with no secret stored in the browser
