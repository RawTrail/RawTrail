# Server Identity Authentication Specification

## Purpose

This capability defines how operators authenticate to the EDR server. Okta OIDC is the primary login path, using PKCE and ID-token verification, with just-in-time provisioning of unknown SSO users onto the seeded `analyst` role. A break-glass account provides an out-of-band recovery path: it is bootstrapped via a single-use token rather than a printed password, lives behind a separate, optionally IP-allowlisted path, and requires both a local password and a WebAuthn assertion. Break-glass authentication is rate-limited tighter than SSO and audited at WARN. Destructive actions require fresh reauthentication, and the model cleanly separates a user (the person) from the identity bindings by which they authenticate.

## Requirements

### Requirement: Okta OIDC is the primary login path

The system SHALL accept operator login via the configured OpenID Connect (OIDC) issuer as the primary authentication path. The provider configuration (issuer, client id, client secret, redirect URL, scopes, JIT toggle, default role) SHALL be sourced solely from the durable OIDC configuration store defined by the `sso-configuration` capability; the login path does not read any `EDR_OIDC_*` environment variable. The login flow MUST start at `GET /api/auth/login`, redirect the browser to the issuer's authorization endpoint with PKCE S256, accept the authorization-code callback at `GET /api/auth/callback`, verify the ID token's signature and standard claims (`iss`, `aud`, `exp`, `iat`, `nonce`), and exchange the resulting identity for a session cookie minted by the existing session capability. A successful callback MUST set the session cookie with `auth_method='oidc'` and redirect the browser to the application's home view. The provider/verifier the login path uses MUST reflect the current stored configuration without requiring a server restart.

#### Scenario: Operator initiates SSO login

- **GIVEN** OIDC is enabled for the deployment via a stored configuration record
- **WHEN** the browser issues `GET /api/auth/login`
- **THEN** the server responds with a 302 to the issuer's authorization endpoint
- **AND** the redirect carries the `client_id`, `redirect_uri`, and scope set from the stored configuration, a server-generated `state` parameter, and a PKCE `code_challenge` with method `S256`

#### Scenario: Successful callback mints a session

- **GIVEN** the operator has authenticated at the IdP and the browser carries a fresh authorization code
- **WHEN** the IdP redirects the browser to `GET /api/auth/callback?code=...&state=...` with a matching `state`
- **THEN** the server exchanges the code, verifies the ID token, and creates a session
- **AND** the session row records `auth_method='oidc'` and the matching identity row
- **AND** the response sets the session cookie and redirects the browser to the application's home view

#### Scenario: Tampered or stale state is rejected

- **GIVEN** the IdP returns a `state` value that does not match the server-issued state cookie or whose associated state cookie has expired
- **WHEN** the callback handler verifies the state
- **THEN** the server returns a non-2xx error response without creating a session
- **AND** an audit row is recorded with decision `error` and reason `oidc.state_mismatch`

#### Scenario: A configuration change applies to the next login without restart

- **GIVEN** OIDC is enabled and an admin updates the stored issuer through the `sso-configuration` API
- **WHEN** an operator initiates `GET /api/auth/login` after the update succeeds
- **THEN** the authorization redirect targets the updated issuer's authorization endpoint with no server restart having occurred

### Requirement: Just-in-time provisioning of unknown SSO users

The system SHALL provision a user account on first successful Okta login when `auth.oidc.allow_jit_provisioning` is enabled and no identity row exists for the incoming `(provider, subject)` pair. The newly-created user SHALL be bound to the deployment's configured default JIT role at the deployment-wide scope (the seeded `analyst` role by default, overridable to another seeded role through the stored OIDC configuration's default-role field set via the Single sign-on admin API). When the stored OIDC configuration names a groups claim, the new user SHALL instead be bound to the role that group to role mapping gives their groups, as the requirement on mapping IdP groups to a role describes; otherwise it MUST NOT take a role from claims. The provisioning SHALL emit an audit row with action `user.created`. When `allow_jit_provisioning` is disabled, an unknown subject SHALL be denied with an audit row whose reason is `oidc.unknown_subject`.

#### Scenario: First Okta login auto-provisions an analyst

- **GIVEN** OIDC is enabled with `allow_jit_provisioning = true` and no identity row for the incoming subject
- **WHEN** the callback handler processes a verified ID token
- **THEN** the server inserts a `users` row with `password_hash = NULL` and `is_breakglass = 0`, an `identities` row keyed by `(provider, subject)`, and a `role_bindings` row to the seeded `analyst` role at the deployment-wide scope
- **AND** the audit log records `action='user.created'` with the actor identity and the resulting user id

#### Scenario: Unknown subject is rejected when JIT is disabled

- **GIVEN** OIDC is enabled with `allow_jit_provisioning = false` and no identity row for the incoming subject
- **WHEN** the callback handler processes a verified ID token
- **THEN** the server returns a non-2xx error response and does not create a user
- **AND** the audit log records the decision with reason `oidc.unknown_subject`

### Requirement: Break-glass account is bootstrapped via single-use token, not a printed password

The system SHALL create at most one break-glass account through a single-use bootstrap token redemption flow rather than by printing a generated password. On first boot with no users in the system, or on operator-initiated reset, the server SHALL insert a `bootstrap_tokens` row whose token bytes are stored hashed, SHALL print the redemption URL (carrying the unhashed token) once on the standard error stream, and SHALL set the token's `expires_at` to the configured `bootstrap_token_ttl`. The token SHALL be single-use; consumption MUST be atomic with the user creation it triggers.

#### Scenario: First boot with empty users prints the redemption URL

- **GIVEN** the server starts with no users
- **WHEN** initialization runs
- **THEN** the server inserts exactly one `bootstrap_tokens` row with `purpose='breakglass_setup'` and `expires_at = now + bootstrap_token_ttl`
- **AND** a banner containing the redemption URL `/admin/break-glass/setup?token=<token>` is written to the standard error stream as a single write
- **AND** the unhashed token does not appear in any structured log; only the bootstrap event with the token id and expiry is logged

#### Scenario: Token redemption sets the password and registers WebAuthn

- **GIVEN** the operator opens the redemption URL in a browser before the token expires
- **WHEN** the operator submits a password of at least 12 characters AND completes WebAuthn registration of a hardware key in the same request
- **THEN** the server creates the break-glass `users` row with `is_breakglass=1`, hashes the password with argon2id, persists the WebAuthn credential, marks the token consumed, and writes an audit row with action `auth.breakglass.bootstrap`
- **AND** the redemption response signs the operator in with a fresh break-glass session

#### Scenario: Expired or already-consumed token cannot be redeemed

- **GIVEN** a bootstrap token whose `expires_at` has passed or whose `consumed_at` is already set
- **WHEN** the operator submits the redemption form
- **THEN** the server returns a non-2xx error and does not create a user or session
- **AND** the audit log records the failed redemption with reason `bootstrap.expired` or `bootstrap.consumed`

### Requirement: Break-glass login lives at a separate path, not on the SSO login page

The system SHALL serve the break-glass login at `/admin/break-glass`. It MUST require both the local password and a successful WebAuthn assertion before minting a session, except that a laptop install's owner MAY sign in with a passkey alone that proved user verification. When an IP allowlist is configured for the break-glass path, a request from an IP not on it SHALL receive `404 Not Found`, so the path's existence is not acknowledged.

#### Scenario: Break-glass UI is reachable from an allowlisted IP

- **GIVEN** the requester's IP is on the configured allowlist (or no allowlist is configured)
- **WHEN** the requester issues `GET /admin/break-glass`
- **THEN** the server returns the break-glass login form (password + WebAuthn challenge)

#### Scenario: Off-allowlist requester receives 404

- **GIVEN** an IP allowlist is configured AND the requester's IP is not on it
- **WHEN** the requester issues any request to `/admin/break-glass` or `/admin/break-glass/setup`
- **THEN** the server returns `404 Not Found` with a body indistinguishable from a generic 404

#### Scenario: Successful break-glass login requires both password and WebAuthn

- **GIVEN** a requester who has supplied a correct break-glass password AND completed a WebAuthn assertion against a registered credential
- **WHEN** the server validates the submission
- **THEN** the server creates a session with `auth_method='local_password'` (with WebAuthn recorded as the second factor), sets the cookie with the break-glass tighter timeouts, and writes an audit row at WARN with action `auth.breakglass.success`

### Requirement: Break-glass authentication is rate-limited and audited at WARN

The system MUST rate-limit break-glass attempts with tighter caps than SSO login: at most 5 attempts per 15 minutes per source IP and at most 10 attempts per hour per _presented email_. The per-email limiter MUST key on the email exactly as presented in the request, regardless of whether an account exists for that email, so the response shape and timing for an unknown email are indistinguishable from those for a known email at the rate-limit layer (preventing account enumeration through differential limiter behavior). The bootstrap-setup endpoint MUST have its own rate bucket of at most 3 attempts per 5 minutes per IP. Every successful break-glass login MUST emit an audit row at WARN so a SigNoz alert can fire on any occurrence. Every failed break-glass authentication MUST emit an audit row recording the failure mode (unknown email, wrong password, WebAuthn failure) without leaking which fact caused the failure to the client.

#### Scenario: Rate limit blocks excessive attempts

- **GIVEN** a source IP has reached the per-IP cap on `/admin/break-glass`
- **WHEN** the IP issues another login attempt
- **THEN** the server returns `429 Too Many Requests` with `Retry-After`
- **AND** the user store is not consulted for that request
- **AND** the audit log records the rate-limit denial

#### Scenario: Successful break-glass emits a WARN audit row

- **GIVEN** a successful break-glass login
- **WHEN** the response is sent
- **THEN** an audit row is recorded at level WARN with `action='auth.breakglass.success'`
- **AND** the structured slog record at WARN carries the user id, the source IP, and the request id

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

### Requirement: A user is the row, an identity is the way to authenticate

The system SHALL distinguish a user (the person) from the identity binding(s) by which the user authenticates. Every user MUST have one or more identity rows; an identity row MUST belong to exactly one user. Identity kinds in the current release are `local_password` (used by the break-glass account) and `oidc` (used by SSO-provisioned accounts). The `(provider, subject)` pair on an identity MUST be globally unique so the same Okta account cannot bind to two users in the same deployment.

#### Scenario: SSO user has exactly one OIDC identity

- **GIVEN** a JIT-provisioned SSO user
- **WHEN** the system queries the user's identities
- **THEN** the result includes exactly one row with `kind='oidc'` keyed by the configured provider and the IdP's subject claim
- **AND** the user's `password_hash` and `password_salt` are NULL

#### Scenario: A single SSO subject cannot be bound to multiple users

- **GIVEN** a SSO callback for a subject that already has an identity bound to a different user
- **WHEN** the callback handler attempts to provision the new identity
- **THEN** the unique constraint on `(provider, subject)` rejects the bind
- **AND** the response is a non-2xx error and an audit row is recorded

### Requirement: Pre-auth cookie signing keys derive from the deployment root secret

The server SHALL sign its pre-authentication cookies (the OIDC state cookie carrying state + nonce + PKCE verifier, and the break-glass WebAuthn challenge-state cookie) with an HMAC key derived from the deployment root secret (`EDR_SECRET_KEY`) via HKDF-SHA256 under a fixed versioned domain-separation label, rather than from a dedicated signing-key environment variable. The root secret SHALL be required on every boot, with the standard `*_FILE` fallback, and the server SHALL refuse to boot when it is absent or shorter than 32 bytes. The server SHALL NOT read a separate `EDR_SESSION_SIGNING_KEY`.

Because the signing key is derived deterministically from the root, every replica that shares the root secret derives the same signing key, so a state or challenge cookie minted on one replica verifies on another. Rotating the root secret changes the derived signing key, which invalidates every active session and every in-flight OIDC sign-in and break-glass ceremony; operators re-authenticate. The same root secret also seeds the host-token HMAC pepper (see the agent-enrollment delta), so a deployment provisions one secret rather than one per purpose.

#### Scenario: Server requires the root secret at boot

- **GIVEN** a server configuration with no `EDR_SECRET_KEY` (and no `EDR_SECRET_KEY_FILE`)
- **WHEN** the server loads its configuration
- **THEN** boot fails with an error naming `EDR_SECRET_KEY`
- **AND** a value shorter than 32 bytes fails boot with a length error

#### Scenario: OIDC state cookie is signed with the derived key

- **GIVEN** a server booted with a valid `EDR_SECRET_KEY` and OIDC enabled
- **WHEN** the login handler mints the OIDC state cookie and the callback later verifies it
- **THEN** the cookie is signed and verified with the key derived from the root secret under the session-signing label
- **AND** no separate `EDR_SESSION_SIGNING_KEY` is consulted

#### Scenario: Replicas sharing the root secret verify each other's pre-auth cookies

- **GIVEN** two server replicas configured with the same `EDR_SECRET_KEY`
- **WHEN** one replica mints an OIDC state cookie and the matching callback is served by the other replica
- **THEN** the second replica derives the same signing key and verifies the cookie successfully

### Requirement: The API accepts a bearer access token as a second transport

The system SHALL authenticate an API request that presents a valid service-account access token in the `Authorization: Bearer` header as the bound service-account principal, alongside the existing browser transport (session cookie + CSRF). Both transports SHALL resolve to the same actor abstraction through one verification step before the authorization chokepoint, so that downstream handlers are transport-agnostic. The bearer-authenticated API boundary SHALL NOT require a CSRF token, because a bearer token is not an ambient credential and is not subject to cross-site request forgery. A request that presents neither a valid session cookie nor a valid bearer token SHALL be rejected with `401 Unauthorized`.

#### Scenario: Bearer token authenticates a service-account principal

- **GIVEN** a valid, unexpired service-account access token
- **WHEN** a request presents it in the `Authorization: Bearer` header to an API route
- **THEN** the request authenticates as the bound service-account principal
- **AND** no session cookie or CSRF token is required

#### Scenario: Cookie transport is unchanged for the browser

- **GIVEN** an operator authenticated with a session cookie
- **WHEN** the operator makes a state-changing request from the browser
- **THEN** the request still requires a valid CSRF token as before

#### Scenario: Neither credential present is unauthorized

- **WHEN** an API request presents neither a valid session cookie nor a valid bearer access token
- **THEN** the server returns `401 Unauthorized`

### Requirement: SSO sign-in maps IdP groups to a role

When the stored OIDC configuration names a groups claim, every successful OIDC sign-in SHALL set the operator's single deployment-wide role from the groups that claim lists in the verified ID token. The role SHALL be the most privileged role the configured mapping gives any listed group, ranked `super_admin`, `admin`, `senior_analyst`, `analyst`, `auditor` from most to least privileged, and the configured default role when no listed group is mapped, including when the token carries no such claim. A group SHALL match a mapping only by its exact name. The claim SHALL be read as a JSON array of group names or as a single group name. This SHALL apply at every sign-in, to a newly provisioned account, an existing one, and an adopted pre-provisioned one, and SHALL replace a role an administrator set by hand, so the identity provider remains the source of truth. A change to an existing account's role SHALL be recorded as a role binding audit row (`authz.role_binding.update`, or `authz.role_binding.create` when the user held no role) attributed to the system principal, carrying the previous and new role, `source` `oidc.groups`, and the mapped groups that matched; a new account's mapped role SHALL be recorded, with the matched groups, on its `user.created` row. Three users SHALL keep their role: one who holds `super_admin`, which no mapping can grant; one whose account is not active; and the last active admin, when the mapped role would leave the deployment without one, in which case the sign-in SHALL still succeed. A role change SHALL be decided again together with the write, so a `super_admin` grant or a disable committed after the sign-in first read the account is not overwritten. When no groups claim is configured, sign-in SHALL NOT change an existing user's role.

#### Scenario: Joining a mapped admin group makes the operator an admin

- **GIVEN** group to role mapping maps the group `edr-admins` to `admin`, and an SSO operator who holds `analyst`
- **WHEN** the operator signs in with an ID token whose groups claim lists `edr-admins`
- **THEN** the operator holds exactly the `admin` role
- **AND** an `authz.role_binding.update` audit row records the change from `analyst` to `admin` with source `oidc.groups` and the matched group

#### Scenario: Leaving the group returns the operator to the default role

- **GIVEN** group to role mapping maps `edr-admins` to `admin`, the default role is `analyst`, and an SSO operator who holds `admin` (with another active admin)
- **WHEN** the operator signs in with an ID token whose groups claim no longer lists `edr-admins`
- **THEN** the operator holds exactly the `analyst` role

#### Scenario: The most privileged mapped role wins

- **GIVEN** group to role mapping maps `edr-auditors` to `auditor` and `edr-senior` to `senior_analyst`
- **WHEN** an operator signs in with an ID token whose groups claim lists both groups
- **THEN** the operator holds exactly the `senior_analyst` role

#### Scenario: A new account is created in its mapped role

- **GIVEN** just-in-time provisioning is enabled, group to role mapping maps `edr-senior` to `senior_analyst`, and no account exists for the subject
- **WHEN** the subject signs in with an ID token whose groups claim lists `edr-senior`
- **THEN** the new account is bound to `senior_analyst` rather than the default role

#### Scenario: A super admin keeps their role

- **GIVEN** group to role mapping is configured and an SSO operator who holds `super_admin`
- **WHEN** the operator signs in with an ID token whose groups map to `analyst`
- **THEN** the operator still holds `super_admin` and no role binding audit row is recorded

#### Scenario: A disabled operator's role is not changed

- **GIVEN** group to role mapping is configured and an SSO operator who holds `analyst` and whose account is disabled
- **WHEN** an OIDC sign-in for that operator carries a group mapped to `admin`
- **THEN** the operator still holds `analyst` and no role binding audit row is recorded

#### Scenario: The last active admin keeps their role and still signs in

- **GIVEN** group to role mapping is configured and the only active admin is an SSO operator
- **WHEN** that operator signs in with an ID token whose groups map to `analyst`
- **THEN** the sign-in succeeds and the operator still holds `admin`

#### Scenario: Without a groups claim, sign-in leaves the role alone

- **GIVEN** no groups claim is configured and an SSO operator whose role an administrator set to `senior_analyst`
- **WHEN** the operator signs in
- **THEN** the operator still holds `senior_analyst`

### Requirement: Break-glass WebAuthn challenges are single-use

The server SHALL accept each break-glass WebAuthn sign-in or reauth challenge once: finishing a ceremony SHALL record the challenge in MySQL, and a challenge already recorded SHALL be refused with 401 and the audit reason `webauthn.challenge_reused`, on every replica. A challenge with no expiry, or past it by the database's UTC clock, SHALL be refused and not recorded, and a record SHALL be deleted an hour after its challenge expired.

#### Scenario: A repeated challenge is refused

- **GIVEN** a passkey that reports a sign count of 0, and a challenge cookie and assertion that signed in once, by the passkey-only or the password sign-in
- **WHEN** the same challenge is submitted again before it expires
- **THEN** it is refused as reused, no session is minted, and a fresh challenge still signs in

#### Scenario: Expired challenge records are swept

- **GIVEN** recorded challenges expired two hours ago, expired a minute ago, and not yet expired
- **WHEN** the identity cleanup runs
- **THEN** only the record expired two hours ago is deleted: the hour's grace outlasts any consume still in flight for a challenge it judged unexpired

#### Scenario: An expired or unexpiring challenge is refused

- **GIVEN** a challenge with no expiry, as a cookie issued before the server enforced challenge timeouts carries, or one already past its expiry
- **WHEN** it finishes a sign-in
- **THEN** it is refused as expired and not recorded, so a replay that validated just before expiry cannot be recorded afresh after the sweep removed the original record

### Requirement: A laptop's passkey sign-in can name no account

On a laptop install, the passkey-only sign-in SHALL accept a challenge requested with no email, which names no account, and SHALL then sign in the break-glass account the passkey's user handle names, refusing a handle that names no break-glass account. The password sign-in SHALL NOT name its account by user handle. A laptop install's setup SHALL ask the authenticator for a discoverable credential, and a server install's SHALL NOT.

#### Scenario: A discoverable passkey signs its owner in

- **GIVEN** a laptop install whose owner registered a discoverable passkey, and a browser that knows no email
- **WHEN** the browser requests the passkey-only challenge with no email, and returns that passkey's assertion, which verified the owner
- **THEN** the challenge listed no credentials, named no account and required user verification
- **AND** a session is minted for the account the user handle names, the sign count is recorded, and the audit row's method is `passkey_only`

#### Scenario: A handle outside break-glass is refused

- **GIVEN** a challenge that named no account
- **WHEN** the assertion's user handle names an account outside break-glass, or no account
- **THEN** it is refused with 401 and no session is minted, and the audit row's reason is `not_breakglass` or `user_not_found`

#### Scenario: Laptop setup asks for a discoverable credential

- **GIVEN** a valid setup token
- **WHEN** setup begins on a laptop install
- **THEN** the registration options ask for a resident key as preferred, so an authenticator that cannot store one still registers
- **AND** on a server install they ask for none

### Requirement: A laptop's owner signs in with their passkey alone

On a laptop install, the server SHALL offer a passkey-only break-glass sign-in whose challenge requires user verification, and SHALL mint a session for a valid assertion that proved it, with no password, auditing the sign-in as passkey-only. It SHALL refuse a challenge that did not require user verification, and any break-glass challenge more than five minutes old. A server install SHALL NOT offer it.

#### Scenario: A verified passkey signs the owner in

- **GIVEN** a laptop install whose owner has a registered passkey
- **WHEN** the owner requests the passkey-only challenge and returns an assertion that verified them
- **THEN** the challenge required user verification, a session is minted and its cookie set with no password given, the sign count is recorded, and the audit row's method is `passkey_only`

#### Scenario: An unverified passkey is refused

- **GIVEN** a laptop install, and the password sign-in's challenge, which does not require user verification
- **WHEN** an assertion against it is sent to the passkey-only sign-in
- **THEN** it is refused with 401, no session is minted, nothing is recorded against the credential, and the audit row's reason is `webauthn.user_verification_required`

#### Scenario: A server install offers no passkey-only sign-in

- **GIVEN** a server install
- **WHEN** a requester posts to the passkey-only challenge or sign-in
- **THEN** neither route is mounted, so each is answered as any unknown path, and no challenge or session is issued

#### Scenario: A challenge expires after five minutes

- **GIVEN** a break-glass challenge, passkey-only or not
- **WHEN** it is validated more than five minutes after it was issued
- **THEN** it is refused as expired, whatever the assertion, since the challenge rides a signed cookie with no server-side row
