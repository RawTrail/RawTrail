# Web UI Specification

## Purpose

The web UI is the analyst- and operator-facing surface of RawTrail. It is where a SOC analyst triages alerts, investigates a process and its network/DNS activity, kills a running process on a host, and where an admin manages the server-driven blocklist policy and reviews the deployed detection content. It is the visible product to anyone who is not an agent or a backend integration: every operator task documented in the MVP plan happens here.

This specification fixes the user-observable behaviour of each page: what an analyst can see and do, how navigation flows between pages, and how authentication boundaries are presented. The product behaviour can then be validated against the spec without reading the React source.

## Requirements

### Requirement: Authenticated entry to the application

The UI SHALL probe the server's session endpoint on application load and SHALL render the login page when the probe indicates no active session. A successful login MUST establish a session and route the user to the application's home view; an invalid login MUST surface a generic error without revealing whether the email or the password was wrong. When the session lapses while the app is already open (an idle or absolute timeout, or a server-side revocation) and any subsequent request to the server is rejected as unauthenticated, the UI MUST return the operator to the login page rather than leaving them on a page that renders a raw transport error such as `API error: 401`. The redirect SHALL preserve the operator's current location so a successful re-login returns them to where they were.

#### Scenario: Anonymous user lands on the login page

- **GIVEN** a browser with no active session cookie
- **WHEN** the user navigates to the application
- **THEN** the UI renders the login page with the configured sign-in controls (SSO and a break-glass entry point)

#### Scenario: Successful login routes to the home view

- **GIVEN** the login page is displayed
- **WHEN** the user submits a valid email and password
- **THEN** the server establishes a session and the UI re-renders into the alert list as the home view

#### Scenario: Failed login shows a non-enumerating error

- **GIVEN** the login page is displayed
- **WHEN** the user submits credentials the server rejects
- **THEN** the UI shows a single generic error such as "invalid email or password"
- **AND** the UI does not distinguish between unknown email and wrong password

#### Scenario: Mid-session expiry returns the operator to login

- **GIVEN** an authenticated operator viewing any page after the load-time session probe has already succeeded
- **WHEN** a subsequent request to the server is rejected as unauthenticated because the session has expired or been revoked
- **THEN** the UI returns the operator to the login page rather than rendering a raw `API error: 401` on the current page
- **AND** the operator's current location is preserved so a successful re-login returns them to where they were

### Requirement: Logout terminates the session

The UI SHALL expose a logout control that, when invoked, requests the server to terminate the active session and returns the user to the login page. After logout, subsequent protected requests MUST receive `401` and the UI MUST render the login page in response.

#### Scenario: Operator logs out

- **GIVEN** an authenticated operator viewing any page
- **WHEN** the operator activates the logout control
- **THEN** the UI requests session termination and re-renders the login page

### Requirement: Process tree visualization

The UI SHALL render the process tree page for a host as a hierarchical visualization in which each node represents a process and edges represent parent-child fork/exec relationships. Activating a process node MUST open a side panel that displays the process's investigation detail. The page MUST support panning, zooming, and a search affordance that jumps the viewport to matching nodes. When the server collapses repeated identical-path siblings into an aggregated node, the UI MUST render that node as a group badge showing the member count (a "×N" affordance) rather than as a single process, and activating the aggregated node MUST expand it in place to reveal the sample of underlying members rather than opening the process detail panel; a member surfaced by that expansion behaves as an ordinary process node. Expanding an aggregated node in place is the affordance for inspecting its members; the page does not carry a separate global flatten control.

When the server reports the read as truncated, the UI MUST display a notice stating how many processes are shown out of how many matched the window, so the analyst is never shown a partial tree that looks complete. The notice MUST name the ways to see the rest, namely narrowing the time range or using search. The UI MUST take both counts from the server's result metadata rather than inferring them from the requested limit or from the number of rendered nodes. When the server does not report the read as truncated, the UI MUST NOT display the notice.

The number that matched is not always affordable to establish, because counting every match over a long history is unbounded work, so the server MAY report it as a FLOOR rather than a total and says which it is. When the server reports the number as a floor, the notice MUST present it as a floor rather than as an exact count, so an analyst reading "of 10,000" is reading a number the server actually established. The UI MUST NOT infer the distinction from the number itself, such as by treating a round figure or the counting bound as a floor: only the server knows whether it finished counting.

#### Scenario: Process tree renders for a host

- **GIVEN** the operator opens a host's process tree page
- **WHEN** the process data loads
- **THEN** the UI renders a hierarchical tree of the host's processes for the selected time window

#### Scenario: Selecting a process opens the detail panel

- **GIVEN** the process tree is displayed
- **WHEN** the operator activates a process node
- **THEN** the UI opens a side panel showing that process's detail

#### Scenario: Repeated siblings render as an aggregated badge

- **GIVEN** a host whose process forest contains a group of repeated identical-path siblings the server collapsed into an aggregated node
- **WHEN** the process tree renders
- **THEN** that group appears as a single node with a "×N" count badge and its individual members are not shown
- **AND** activating the aggregated node expands it in place to reveal the sample of underlying members

#### Scenario: A truncated tree tells the analyst what is missing

- **GIVEN** a host whose window matched more processes than the server returned
- **WHEN** the process tree renders
- **THEN** the UI shows a notice naming the number of processes shown and the number that matched
- **AND** the notice names narrowing the time range or using search as the ways to see the rest

#### Scenario: A complete tree shows no truncation notice

- **GIVEN** a host whose window matched no more processes than the server returned
- **WHEN** the process tree renders
- **THEN** the UI shows no truncation notice

#### Scenario: A total the server could not establish exactly is shown as a floor

- **GIVEN** a truncated read whose result metadata reports the matched total as a floor rather than an exact count
- **WHEN** the process tree renders
- **THEN** the notice presents that number as a lower bound rather than as the number that matched
- **AND** the same number reported as exact is presented without qualification

### Requirement: Process detail content

The process detail panel SHALL render, for the selected process: the path, the argument vector, the UID, the GID, the SHA-256 hash, the code-signing verdict together with the signing identity and team identifier (the verdict only for a process that has exec'd, mirroring the tree's fork-only rule), the network connections attributed to the process, the DNS queries attributed to the process, and the re-exec chain (the prior process generations that led to the current image). The command line, path, SHA-256 hash, cdhash (when present), signing identity, and team identifier MUST each be copyable in one click. The panel MUST expose a "Kill process" control that issues a kill command targeting the selected PID.

#### Scenario: Process detail surfaces investigation fields

- **GIVEN** the operator selects a process
- **WHEN** the detail panel renders
- **THEN** the panel shows the path, args, UID, GID, SHA-256, the code-signing verdict with signing identity and team identifier, attributed network connections, attributed DNS queries, and the re-exec chain (when present)

#### Scenario: Evidence fields copy in one click

- **GIVEN** the detail panel is displayed for a signed process
- **WHEN** the operator activates a copy control
- **THEN** the corresponding value (command line, path, SHA-256, cdhash, signing identity, or team identifier) is copied to the clipboard

#### Scenario: Verdict distinguishes the signer categories

- **GIVEN** processes signed as Apple platform, Developer ID, ad-hoc, and one reporting no code-signing block
- **WHEN** each process's detail panel renders
- **THEN** the verdicts read Apple platform, Developer ID with the team identifier, ad-hoc, and unsigned respectively

#### Scenario: Operator kills a running process

- **GIVEN** the process detail panel is displayed for a process that has not exited
- **WHEN** the operator activates the kill control
- **THEN** the UI issues a kill command for that PID and reflects the command's lifecycle state (pending, completed, or failed)

### Requirement: Alert list filtering and lifecycle controls

The UI SHALL provide an alert list page that defaults to open alerts, supports filtering by status and by severity, and shows each alert's severity badge and MITRE technique tags. Each row MUST expose lifecycle controls that allow the operator to acknowledge, resolve, and reopen an alert; the affected row's status MUST update on success.

#### Scenario: Default view shows only open alerts

- **GIVEN** the operator opens the alert list
- **WHEN** the page first renders
- **THEN** only alerts whose status is `open` are visible

#### Scenario: Operator changes the status filter

- **GIVEN** the alert list is displayed
- **WHEN** the operator selects a different status filter (e.g. `acknowledged`, `resolved`, or all)
- **THEN** the visible rows refresh to match the new filter

#### Scenario: Operator acknowledges an open alert

- **GIVEN** an open alert is visible
- **WHEN** the operator activates the acknowledge control
- **THEN** the alert's status transitions to `acknowledged` and the row reflects the new status

### Requirement: Alert pivots to the host process tree

The UI SHALL provide a control on each alert in the list that pivots into the alerted host's process tree page anchored at the moment the alert fired. The receiving page MUST present the alert's metadata (severity, title, time) as a breadcrumb and MUST default the time window to one wide enough to display historical alerts. The receiving page MUST also render the finding's description and MITRE technique tags, each technique tag linking to the rule's documentation page, so the analyst sees what fired and why independent of the graph state.

The breadcrumb's title MUST route the analyst to what raised the alert, and which route depends on what raised it. A detection rule the catalog documents MUST link to that rule's documentation page. An application-control alert, whose rule identifier names a policy rule rather than a catalog rule, MUST link to the policy that owns the matched rule. An alert whose rule is neither, such as a registered non-detection absent from the catalog, MUST render as plain text rather than linking to a page that will report the rule as unknown. Linking an identifier the destination cannot resolve is worse than not linking it, which is why the fallback is a deliberate branch rather than an omission.

The breadcrumb MUST describe the alert the page is currently addressing, not whichever alert's detail happens to be loaded. Moving between two alerts without leaving the page replaces the address before the new detail arrives, so during that window the page MUST render no breadcrumb rather than the previous alert's. A breadcrumb left behind is not merely stale text: its title links to what raised the PREVIOUS alert, and its lifecycle controls act on the previous alert's id, so acknowledging what appears on screen would triage an alert the analyst has already left.

The receiving page's alert detail surface MUST show the alert's current status and expose its lifecycle controls (acknowledge, resolve, reopen), and the status MUST update on success. This is the single triage surface for the alert: the process detail panel MUST NOT restate the alert or duplicate its lifecycle controls, and instead references the process's alerts as links to their alert page.

When the alert is not attributed to a single process (a process-optional finding, where the attacker has no live process and the alert keys on an artifact such as a LaunchDaemon registration), the page MUST NOT render a silent blank canvas. It MUST instead present an explicit explanation that the detection is not tied to a running process, alongside an opt-in control that widens the view to the surrounding host activity. The page MUST NOT auto-expand to the full host tree. The explanation MUST survive a page reload of the alert link rather than depending on a non-persisted view toggle. Because triage lives on the alert detail surface rather than on a process node, a process-optional alert (which has no process node to select) MUST still be triageable from this page.

#### Scenario: Operator pivots from an alert to the host context

- **GIVEN** an alert is visible in the alert list
- **WHEN** the operator activates the alert's primary link
- **THEN** the UI navigates to the host's process tree pinned to the alert's time
- **AND** the receiving page renders an alert breadcrumb identifying severity, title, and time

#### Scenario: Operator pivots from a process-optional alert

- **GIVEN** an alert that is not attributed to a single process (its process id is zero)
- **WHEN** the operator pivots into the host's process tree from that alert
- **THEN** the page renders the finding's description and MITRE technique tags
- **AND** the page presents an explicit explanation that the detection is not attributed to a single process instead of a blank canvas
- **AND** the page offers an opt-in control to widen the view to the surrounding host activity rather than auto-expanding the full host tree

#### Scenario: Operator triages the alert from its detail surface

- **GIVEN** the operator has pivoted onto an alert's page
- **WHEN** the operator activates the acknowledge control on the alert detail surface
- **THEN** the alert's status transitions to acknowledged and the detail surface reflects the new status
- **AND** the process detail panel does not restate the alert or offer its own acknowledge / resolve controls

#### Scenario: A process-optional alert is triageable from the alert page

- **GIVEN** a process-optional alert (its process id is zero, so there is no process node to select) is open on its page
- **WHEN** the operator acknowledges it from the alert detail surface
- **THEN** the alert's status transitions to acknowledged even though no process node was selected

#### Scenario: Alert title routes to whatever raised the alert

- **GIVEN** an alert raised by a detection rule the catalog documents
- **WHEN** the analyst opens the alert
- **THEN** the title links to that rule's documentation page

- **GIVEN** an application-control alert, whose rule identifier names a policy rule
- **WHEN** the analyst opens the alert
- **THEN** the title links to the policy that owns the matched rule

- **GIVEN** an alert whose rule is neither documented nor an application-control rule
- **WHEN** the analyst opens the alert
- **THEN** the title renders as plain text and links nowhere

#### Scenario: The breadcrumb never outlives the alert it describes

- **GIVEN** the analyst is on one alert's page and moves to another alert without leaving the page
- **WHEN** the second alert's detail has not arrived yet
- **THEN** the page renders no breadcrumb, rather than the first alert's title, link, and lifecycle controls
- **AND** once a policy lookup fails for the alert on screen, the title renders as plain text even if that same rule resolved earlier in the session

### Requirement: ATT&CK coverage page

The UI SHALL provide a coverage page that renders the rule-to-technique mapping in the same shape the upstream MITRE ATT&CK Navigator uses, grouped by tactic. Each covered technique MUST link to its upstream MITRE reference, and the rule identifiers that cover a technique MUST link to that rule's documentation page. The page MUST also expose a control to download the underlying Navigator layer JSON.

Technique names and tactic assignments SHALL come from the published ATT&CK release the layer declares, not from a mapping maintained alongside the rules: a rule's tactic tags describe the rule rather than any one of its techniques, and a technique's tactics are a property of ATT&CK. A technique SHALL be rendered under every tactic ATT&CK assigns it, as the upstream matrix does, so a tactic covered only through a technique's secondary assignment is not shown as uncovered.

Where the page offers an action whose destination requires a permission the coverage page itself does not, it SHALL offer that action only to operators holding the destination's permission, so no operator is sent to a page they cannot open. The information beside such an action SHALL remain visible regardless.

#### Scenario: Coverage page renders technique groups

- **GIVEN** the server reports at least one covered technique
- **WHEN** the operator opens the coverage page
- **THEN** the UI renders technique rows grouped by ATT&CK tactic
- **AND** each technique id links to its upstream MITRE page
- **AND** each covering rule id links to that rule's documentation page

#### Scenario: A technique appears under every tactic it belongs to

- **GIVEN** a covered technique that ATT&CK assigns to more than one tactic
- **WHEN** the operator opens the coverage page
- **THEN** the technique is listed under each of those tactics
- **AND** its name is the one the published ATT&CK release gives it, not its bare identifier

#### Scenario: A tuning action is offered only where it can be followed

- **GIVEN** an operator without permission to read detection tuning
- **WHEN** the operator opens the coverage page
- **THEN** the count of techniques covered only by silent rules is still shown
- **AND** no link to the tuning page is offered

#### Scenario: Operator exports the Navigator layer

- **GIVEN** the coverage page is displayed
- **WHEN** the operator activates the export control
- **THEN** the browser downloads the Navigator layer JSON for the current coverage

### Requirement: Per-rule documentation page

The UI SHALL provide a rule documentation page reachable by rule id from the coverage page and from the alert breadcrumb. The page MUST render the rule's title, summary, severity, ATT&CK technique mapping, event types, description, false-positive sources when present, and limitations when present. An unknown rule id MUST land on an empty state pointing back to the coverage page rather than producing a hard error.

#### Scenario: Rule detail renders documented fields

- **GIVEN** a registered rule with documentation
- **WHEN** the operator navigates to that rule's detail page
- **THEN** the UI renders the rule's title, summary, severity, ATT&CK techniques, event types, and description
- **AND** when the rule declares false positives or limitations, those sections render

#### Scenario: Unknown rule id renders a navigable empty state

- **GIVEN** a rule id that the server does not know about
- **WHEN** the operator navigates to that rule's detail page
- **THEN** the UI renders an empty state that links back to the ATT&CK coverage page

### Requirement: Navigation and action affordances are capability-gated

The UI SHALL hide navigation entries and action controls that the authenticated operator's effective permission set (obtained from the session probe) does not authorize, so an operator is not shown affordances they cannot use. A navigation entry SHALL be hidden when the permission set does not contain the read action that gates its destination surface. An action control SHALL be hidden when the permission set does not contain the action that the control performs. Gating SHALL be derived solely from the server-provided permission set; the UI SHALL NOT contain its own mapping from role names to permitted actions. Hiding an affordance is a usability measure only and SHALL NOT be relied upon as access control; the server remains authoritative for every action.

The action a surface is gated on SHALL be the action the server gates that surface's own data on. A surface gated on more than the server asks refuses an operator the server would have answered, which is a page withheld from someone entitled to it rather than a safety margin. A surface gated on less is reached and then fails, which is how a raw transport error arrives at an operator who should have been told they lack access. Neither direction is safe by default, so neither is the one to guess.

A surface SHALL NOT be left ungated in order to give the landing redirect something to resolve to. An operator holding no actions has no surface to land on, and saying so is the honest answer; sending them to whichever surface happens to be ungated answers with that surface's own failure instead.

Where one page reads a surface the operator may not hold, that part of the page SHALL be gated on its own action rather than the page's. A page admitted on one action does not thereby admit every call it makes.

#### Scenario: Application control entry hidden without read access

- **GIVEN** an operator whose permission set does not contain `application_control.read`
- **WHEN** the authenticated application renders its navigation
- **THEN** the Application control navigation entry is not shown
- **AND** navigating directly to the Application control route does not present the surface

#### Scenario: Application control entry shown with read access

- **GIVEN** an operator whose permission set contains `application_control.read`
- **WHEN** the navigation renders
- **THEN** the Application control navigation entry is shown

#### Scenario: Kill process control hidden without the action

- **GIVEN** an operator whose permission set does not contain `host.kill_process`
- **WHEN** the operator opens a process's detail
- **THEN** the Kill process control is not rendered

#### Scenario: Kill process control shown with the action

- **GIVEN** an operator whose permission set contains `host.kill_process`
- **WHEN** the operator opens a process's detail
- **THEN** the Kill process control is rendered and can be invoked

#### Scenario: The rule catalogue is reached on the action its data needs

- **GIVEN** an operator whose permission set contains `alert.read` and not `rule_content.read`
- **WHEN** the operator opens the rule catalogue
- **THEN** the catalogue is presented
- **AND** the rules it lists are shown

#### Scenario: A rule's detail and its monitor records follow the catalogue

- **GIVEN** the same operator
- **WHEN** they open a rule's detail, and that rule's monitor records
- **THEN** both are presented

#### Scenario: The built-in rules panel is gated on its own action

- **GIVEN** an operator holding `alert.read` and not `rule_content.read`
- **WHEN** they open the rule catalogue
- **THEN** the panel reporting which built-in rules the deployment runs is not rendered
- **AND** no failed read of it is shown in its place

#### Scenario: Coverage is gated rather than relied on as a landing

- **GIVEN** an operator whose permission set contains no actions
- **WHEN** they sign in and are redirected to a landing surface
- **THEN** they are shown the no-access state
- **AND** they are not shown a raw transport error

### Requirement: Authorization denials degrade gracefully

The UI SHALL present an authorization denial as a clear, human-readable no-access state and SHALL NOT surface a raw transport error such as `API error: 403`. When the server denies a request the UI believed was permitted (for example because the operator's role changed after the session permission set was fetched), the UI SHALL render the no-access state for that surface or action AND SHALL refresh the permission set from the session endpoint so subsequent rendering reflects the operator's current permissions. The refetch SHALL be deduplicated and throttled so that multiple gated components failing at once, or repeated denials in quick succession, collapse to a single in-flight request rather than a storm of session-endpoint calls. When the permission set is unavailable (for example an older server that does not return one), the UI MAY render affordances optimistically but MUST still degrade any resulting denial gracefully, so an absent permission set can never grant access; only the server can.

#### Scenario: Deep-link to a gated surface shows a no-access state

- **GIVEN** an operator whose permission set does not contain `application_control.read`
- **WHEN** the operator navigates directly to the Application control route
- **THEN** the UI shows a no-access message indicating the operator lacks access to that surface
- **AND** the UI does not display a raw `API error: 403`

#### Scenario: Mid-session revocation degrades and refetches

- **GIVEN** an operator who held an action and whose role binding was revoked after their session permission set was fetched
- **WHEN** the operator invokes the affected action and the server responds 403
- **THEN** the UI renders the no-access state for that action
- **AND** the UI refetches the session permission set so the corresponding affordance is hidden on subsequent renders

#### Scenario: Simultaneous denials collapse to one refetch

- **GIVEN** an operator whose role was revoked mid-session and a page that renders several gated affordances at once
- **WHEN** multiple of those affordances trigger an authorization denial in quick succession
- **THEN** the UI issues at most one in-flight refetch of the session permission set rather than one per denial
- **AND** subsequent renders reflect the refreshed permission set

### Requirement: Detection configuration admin views

The web UI SHALL provide an authenticated admin surface to view and edit detection configuration: per-rule mode (alert / monitor / disabled), an optional severity override, and false-positive exclusions. All three modes MUST be operator-selectable. Monitor was previously excluded on the grounds that it was a legacy value with no review surface; it is now the mode most of the catalog runs in, and leaving it unselectable made promotion one-way, since a rule moved out of monitor could not be put back. The per-rule mode and severity controls MUST render uniformly for every registered rule (driven from the rule catalog), so a newly added rule appears without bespoke UI, and the table MUST show each rule's declared (default) severity alongside the optional override. The exclusion editor MUST let an operator create and delete global-scope exclusions with a typed match type, a value, a reason, and an optional expiration, and MUST surface the existing entries with their creation time and their author resolved to a display label: a human user's email, a service account's name, or "system" for the system principal, falling back to the raw principal identifier when the principal cannot be resolved. The match-type picker MUST offer only the match types the selected rule consults (sourced from the rule catalog's per-rule supported set), and MUST reset its selection when the rule changes, so an operator cannot submit an exclusion whose match type the rule would silently ignore.

When an operator changes a rule's mode to one that makes the rule do LESS, the UI MUST capture an operator-supplied reason before the change is submitted, because that reason is recorded in the audit trail. Alert, monitor and disabled rank in that order by what the rule does: alert raises, monitor records, disabled produces nothing. A change that restores or increases what a rule does, and a severity-only edit, MAY use a system-generated reason. The prompt MUST describe the change being made rather than assuming it is a disable, since disabling is no longer the only reducing choice. Mutations MUST go through the authenticated admin API and are subject to the same RBAC the API enforces. Per-rule schema-driven settings beyond mode + severity, exclusion editing, and host-group-scoped configuration are deferred to a later change (they land with the editable host groups and per-rule config-schema work).

The rule detail view SHALL report the mode a rule runs in and whether an operator setting or the rule's own declaration produced it, rather than reporting only the declaration. It SHALL show this beside the rule's severity whenever the rule does not alert, or alerts having been moved off the mode it declares, because a severity read alone is a promise a non-alerting rule does not make. A rule that alerts and declares alert needs no such row. The mode's VALUE SHALL be distinguishable from the sentences that explain and qualify it, since the value is what a reader scans the row for and the explanation runs to several sentences: presented as undifferentiated text the row reads as one sentence beginning with a word that happens to be the answer.

#### Scenario: An operator adds an exclusion from the UI

- **GIVEN** an authenticated operator with detection-config write access
- **WHEN** they add an exclusion with a match type, value, and reason
- **THEN** the exclusion is created through the admin API
- **AND** it appears in the exclusion list with its creation time and its author shown as a resolved label (a user's email or a service account's name)

#### Scenario: Per-rule mode and severity controls render for every rule

- **GIVEN** the rule catalog registers a set of rules
- **WHEN** an operator opens the detection-configuration admin view
- **THEN** every registered rule shows mode and severity-override controls without UI changes specific to that rule
- **AND** each rule's declared default severity is shown alongside its optional override

#### Scenario: Disabling a rule requires an operator reason

- **GIVEN** an authenticated operator with detection-config write access
- **WHEN** they set a rule's mode to disabled
- **THEN** the UI captures an operator-supplied reason before submitting the change
- **AND** restoring the rule to alert or editing only its severity override does not require an operator-supplied reason (a system-generated reason is recorded instead)

#### Scenario: Monitor is an operator-selectable mode

- **GIVEN** an authenticated operator viewing the rule-modes table
- **WHEN** they open a rule's mode control
- **THEN** alert, monitor and disabled are all offered, for every rule
- **AND** moving an alerting rule to monitor captures an operator-supplied reason, with a prompt that describes moving to monitor rather than disabling
- **AND** moving a disabled rule to monitor is applied with a system-generated reason, because the rule does more than it did

#### Scenario: The rule detail view reports the mode a rule runs in

- **GIVEN** a rule that declares `monitor` and an operator setting that puts it in `disabled`
- **WHEN** an operator opens the rule's detail view
- **THEN** the view reports the rule as disabled, not as monitor
- **AND** it says an operator setting put it there
- **AND** a rule with no setting is reported in its declared mode, attributed to the rule rather than to an operator

#### Scenario: Exclusion author is shown as a resolved email

- **GIVEN** an exclusion whose author is a known user
- **WHEN** the operator views the exclusions list
- **THEN** the Created by column shows that user's email
- **AND** an exclusion whose author cannot be resolved falls back to the raw principal identifier

#### Scenario: Exclusion author shows a service account name

- **GIVEN** an exclusion whose author is a service account
- **WHEN** the operator views the exclusions list
- **THEN** the Created by column shows that service account's name rather than the raw principal identifier

#### Scenario: Exclusion match-type picker offers only the supported types for a rule

- **GIVEN** the rule catalog reports each rule's supported exclusion match types
- **WHEN** an operator selects a rule in the exclusion editor
- **THEN** the match-type picker offers only that rule's supported match types
- **AND** selecting a different rule resets the match-type selection to that rule's supported set

### Requirement: Admin settings exposes a user-management page

The web UI SHALL provide a user-management page in the Admin settings area that lists operators with their role and account status and lets an authorized admin change a user's role and enable or disable a user. The page and its controls SHALL be gated on the operator's permissions: the page requires `user.read`, and the role and status controls require `user.manage`. An operator lacking the grant SHALL NOT be shown the page or its mutation controls.

#### Scenario: The users page lists operators and changes a role

- **GIVEN** an admin viewing the user-management settings page
- **WHEN** the page loads and the admin selects a new role for a listed user
- **THEN** the list shows each user with their role and status
- **AND** the new role is submitted to the user-management API

### Requirement: Account menu conceals the signed-in identity until opened

The account menu in the top navigation SHALL NOT render the signed-in user's email in the always-visible bar. The collapsed trigger SHALL show only a non-identifying avatar (the email's first initial) and, for a break-glass session, the auth-method badge. The signed-in email SHALL be revealed only inside the account-menu dropdown, which opens on an explicit operator action. The trigger SHALL carry an accessible name so assistive technology can identify it even though it has no visible text label. This prevents passive disclosure of the operator's account to anyone viewing the screen, while keeping the identity one click away for a deliberate "who am I signed in as" check.

#### Scenario: The signed-in email is hidden until the account menu is opened

- **GIVEN** an operator is signed in and viewing any application page
- **WHEN** the account menu is collapsed (its default state)
- **THEN** the signed-in email is not present in the rendered page
- **AND** when the operator opens the account menu, the dropdown reveals the signed-in email

### Requirement: The settings area manages webhook destinations

The web UI SHALL provide a Webhooks section in the admin settings area that lists destinations and offers controls to add, edit, disable, delete, and test a destination, and that shows recent per-destination delivery outcomes. The section and its controls SHALL be gated on the operator's `webhook.manage` permission via the `useCan()` seam: an operator lacking the grant SHALL NOT see the section. The signing secret SHALL be entered write-only and SHALL NOT be displayed after it is saved.

#### Scenario: An admin adds a destination from the settings area

- **GIVEN** an admin viewing the settings area who holds `webhook.manage`
- **WHEN** they open the Webhooks section, add a destination with a URL and secret, and submit
- **THEN** the destination is sent to the configuration API and the refreshed list shows it without its secret

#### Scenario: An operator tests a destination from the UI

- **GIVEN** an admin viewing the Webhooks section
- **WHEN** they trigger a test delivery for a destination
- **THEN** the immediate outcome is shown in the UI

#### Scenario: The Webhooks section is hidden without the manage grant

- **GIVEN** an operator viewing the settings area who does not hold `webhook.manage`
- **WHEN** the settings area renders
- **THEN** the Webhooks section is not shown

#### Scenario: The secret field is write-only

- **GIVEN** an admin editing an existing destination
- **WHEN** the edit form renders
- **THEN** the signing-secret field is empty rather than prefilled from the server

### Requirement: The users page pre-provisions a new user and distinguishes the pending state

The web UI SHALL provide an "Add user" control on the user-management page that opens a form taking an email and a bindable role and submits it to the pre-provisioning API, then refreshes the list. The control SHALL be gated on the operator's `user.invite` permission via the `useCan()` seam: an operator lacking the grant SHALL NOT be shown the control. A pre-provisioned account (status `provisioned`) SHALL be rendered with a distinct pending indicator so it is visually distinguishable from active and disabled users immediately after creation.

#### Scenario: An admin pre-provisions a user from the users page

- **GIVEN** an admin viewing the user-management page who holds `user.invite`
- **WHEN** they open the add-user form, enter an email and select a role, and submit
- **THEN** the email and role are sent to the pre-provisioning API
- **AND** the refreshed list shows the new user with a pending indicator

#### Scenario: The add-user control is hidden without the invite grant

- **GIVEN** an operator viewing the user-management page who does not hold `user.invite`
- **WHEN** the page renders
- **THEN** the add-user control is not shown

### Requirement: The Hosts list surfaces per-host health

The web UI SHALL show each host's overall health status in the Hosts list as a badge distinct from the existing online/offline indicator, so that a host whose sensor is not activated is visually distinguishable from a healthy host at a glance. A host whose health is unknown SHALL render a neutral badge rather than a healthy one.

#### Scenario: An unhealthy host shows a needs-attention badge

- **GIVEN** a host whose overall health status is unhealthy
- **WHEN** the Hosts list renders
- **THEN** the host's row shows a needs-attention health badge distinct from its online/offline pill

#### Scenario: A host with unknown health shows a neutral badge

- **GIVEN** a host whose overall health status is unknown
- **WHEN** the Hosts list renders
- **THEN** the host's row shows a neutral health badge and not a healthy one

### Requirement: The host detail surfaces the health conditions

The web UI SHALL surface the host's agent-health rollup and per-component conditions inside the host header's Details popover rather than as a standalone panel. The Details trigger SHALL carry an attention marker (a coloured dot: amber when the rollup is degraded, red when it is unhealthy) only when the agent is not healthy, so a healthy or not-yet-reported host shows no health chrome in the always-visible header and a problem is visible at a glance without opening the popover. Opening the popover SHALL reveal the agent-health rollup as a single self-describing status pill (for example "Agent healthy" or "Agent needs attention") together with each component condition: the component, its status, a human-readable message, and how long it has been in its current state. When a required extension is not activated the message SHALL make the required action legible to an operator, for example that the security extension needs attention.

Every component SHALL be laid out the same way as every other component in the same popover. The panel is read by scanning it for the provider that is broken, and a layout that depends on how long a provider's name happens to be gives that scan a shape change carrying no information: presented as one wrapping line, a short name such as "DNS proxy" leaves room for its message beside it while longer names push theirs onto the next line, so components in one popover render in two shapes at one width. A component with no message or no recorded transition SHALL NOT leave an empty line where they would have been.

The popover SHALL also list the host's recorded sensor faults, beneath the component conditions and only when there are any, so a host with none shows no extra chrome. Each fault SHALL show the part at fault and, where the fault says why its repair gave up, that reason in words rather than as a wire value. An open fault SHALL show how long ago it began. A resolved fault SHALL show how long it LASTED and when it ended, because how long the host went uncaptured is the number the record exists to give. Open faults SHALL be listed before resolved ones. A resolved fault SHALL still be listed after its component has recovered, and SHALL NOT raise the Details trigger's attention marker, which answers whether the host needs someone now.

The change from the prior requirement is the list of recorded sensor faults in the popover.

#### Scenario: The detail lists a component with its message and age

- **GIVEN** a host whose security extension is unhealthy with a not-activated message
- **WHEN** an operator opens the host header's Details popover
- **THEN** the popover shows the security extension with its unhealthy status, its message, and how long it has been in that state
- **AND** the Details trigger carried an attention dot before it was opened

#### Scenario: A fully healthy host shows a single healthy rollup

- **GIVEN** a host whose every component is healthy
- **WHEN** the operator views the host header
- **THEN** the Details trigger shows no attention dot
- **AND** opening the popover reveals a single "Agent healthy" status pill and the per-component conditions

#### Scenario: Every component is laid out the same way

- **GIVEN** a host reporting several components whose names differ in length
- **WHEN** an operator opens the host header's Details popover
- **THEN** each component's message begins on its own line rather than beside the component's name
- **AND** every component's message begins at the same horizontal position

#### Scenario: The detail lists recorded sensor faults

- **GIVEN** a host with an open sensor fault and a resolved one
- **WHEN** an operator opens the host header's Details popover
- **THEN** the popover lists both, the open one first, each with the part at fault and why its repair gave up
- **AND** the open fault shows how long ago it began and the resolved fault shows how long it lasted

#### Scenario: A recovered host keeps its fault history without an attention marker

- **GIVEN** a host that is healthy now and has a resolved sensor fault
- **WHEN** the operator views the host header and opens the Details popover
- **THEN** the Details trigger shows no attention marker
- **AND** the popover still lists the resolved fault with how long it lasted

### Requirement: Alert list is the home view

The application root SHALL route to the alert list, except on a `laptop` profile, where it SHALL route to Agent sessions for an operator who can read them. An operator who cannot read the home surface but can open another navigation entry SHALL land on the first one their permissions confer, in display order, derived from the same permission-gated navigation model that renders the entries, rather than a no-access state.

#### Scenario: Root routes to the alert list

- **GIVEN** an authenticated operator whose permission set contains `alert.read`, on a `server` profile
- **WHEN** the operator navigates to the application root
- **THEN** the UI renders the alert list

#### Scenario: Operator without alert read lands on their first permitted surface

- **GIVEN** an authenticated operator whose permission set does not contain `alert.read` but confers another navigation entry
- **WHEN** the operator navigates to the application root
- **THEN** the UI routes to the first navigation entry in display order that the operator's permission set confers
- **AND** no no-access state is rendered for the landing itself

### Requirement: Alert-first navigation order

The top navigation SHALL present its entries in the order Alerts, Hosts, Agent sessions, Search, Application control, Rules, subject to the capability gating that hides entries the operator cannot read. The Hosts entry SHALL be active on the host list and a host's page. An entry whose section holds more than one surface SHALL be active on any of them, so an operator moving between them is not told they have left it.

#### Scenario: Navigation lists Alerts first

- **GIVEN** an authenticated operator whose permission set confers every navigation entry
- **WHEN** the authenticated application renders its navigation
- **THEN** the entries appear in the order Alerts, Hosts, Agent sessions, Search, Application control, Rules

#### Scenario: Hosts entry active on host detail

- **GIVEN** an authenticated operator viewing a host's process tree page
- **WHEN** the navigation renders
- **THEN** the Hosts entry is highlighted as the active entry

#### Scenario: The Rules entry stays active on coverage

- **GIVEN** an authenticated operator viewing the coverage surface
- **WHEN** the navigation renders
- **THEN** the Rules entry is highlighted as the active entry

### Requirement: Host list page

The UI SHALL render an enrolled host list on a dedicated hosts page reachable from the Hosts navigation entry. The page SHALL open with a fleet-overview summary of how many hosts are online, how many are offline, and the total host count, computed from the same online/offline classification used by the rows. Each row MUST identify the host by its enrollment hostname over its full hardware identifier (falling back to the hardware identifier alone when no enrollment hostname is known), show the host's platform, show whether it is online or offline by comparing the host's last-seen timestamp to the current time, and show the host's running event count. A host MUST be classified online when its last-seen timestamp is within the last 5 minutes and offline otherwise. Activating a row MUST navigate to that host's process tree.

The per-host platform column maps the server's platform value to a display label and shows "unknown" for a host with no recorded platform.

#### Scenario: Host list renders rows for enrolled hosts

- **GIVEN** the server has at least one enrolled host
- **WHEN** the operator opens the hosts page
- **THEN** the UI renders a row per host with the host identity, an online/offline pill, the event count, and a relative last-seen label

#### Scenario: Host list shows hostname and a fleet summary

- **GIVEN** the server returns hosts with enrollment hostnames, plus one host with no enrollment hostname
- **WHEN** the operator opens the hosts page
- **THEN** the UI shows a summary of online, offline, and total host counts
- **AND** each host cell shows the enrollment hostname over the full hardware identifier, and a host with no enrollment hostname shows the hardware identifier alone

#### Scenario: Host rows show the host platform

- **GIVEN** the server returns a darwin host, a windows host, and a host with no platform
- **WHEN** the operator opens the hosts page
- **THEN** each row shows a platform label, mapping darwin to macOS and windows to Windows
- **AND** the host with no platform shows "unknown"

#### Scenario: Clicking a host opens its process tree

- **GIVEN** the host list is displayed
- **WHEN** the operator activates a host row
- **THEN** the UI navigates to the process tree page scoped to that host id

### Requirement: The alert list identifies a host by name

The alert list's Host column SHALL identify each alert's host by its enrollment hostname, falling back to the full hardware identifier only when no enrollment hostname is known, matching the host list and the search results so an analyst reads a recognizable name rather than a hardware UUID. The full hardware identifier SHALL remain available (for example in the control's tooltip), and the host control SHALL continue to open that host's process tree.

#### Scenario: Alert list shows the enrollment hostname

- **GIVEN** alerts whose hosts have enrollment hostnames, plus one alert on a host with no known hostname
- **WHEN** the alert list renders
- **THEN** each alert's Host cell shows the host's enrollment hostname
- **AND** the alert on the host with no known hostname shows that host's hardware identifier instead

### Requirement: The process detail omits a self-referential alert link

When the process detail panel is opened from an alert's page, its "Related alerts" references SHALL omit the alert whose page is currently open, so the panel never links back to the page the operator is already on. Every other alert on the process SHALL still be listed. When the panel is opened outside an alert context, every alert on the process SHALL be listed.

#### Scenario: Related alerts omit the alert whose page is open

- **GIVEN** a process has two alerts and the operator is on one of those alert's pages
- **WHEN** the process detail panel lists the process's Related alerts
- **THEN** the alert whose page is open is omitted from the list
- **AND** the process's other alert is still shown as a link to its alert page

### Requirement: The process tree hides the system-noise toggle when it changes nothing

The process tree's "Show system" toggle (which reveals system-path processes hidden by default) SHALL be offered only when flipping it would change the rendered tree. When the current view has no hidden system-path process to reveal (for example an alert chain whose only system-path nodes are the alerted process and its ancestors, which are shown regardless), the toggle SHALL NOT be rendered, so the operator is never presented with a control that does nothing.

#### Scenario: The toggle is hidden when there is no system noise to reveal

- **GIVEN** a process tree whose visible nodes include no system-path process that is hidden by default
- **WHEN** the tree renders
- **THEN** the "Show system" toggle is not shown

#### Scenario: The toggle is shown when system processes are hidden

- **GIVEN** a process tree that contains a system-path process hidden by default
- **WHEN** the tree renders
- **THEN** the "Show system" toggle is shown so the operator can reveal it

### Requirement: The kill action is disabled once the process has exited

The process detail panel's "Kill process" control SHALL be disabled when the process has already exited, because a kill targets a live PID and after exit that PID is either free or reused by an unrelated process, so a kill-by-pid could terminate the wrong process. The disabled control SHALL make the reason legible (that the process has already exited).

#### Scenario: An exited process cannot be killed from the detail panel

- **GIVEN** a process whose detail panel is open and which has an exit time
- **WHEN** the operator views the "Kill process" control
- **THEN** the control is disabled and indicates that the process has already exited
- **AND** activating it dispatches no kill command

### Requirement: Process node conviction evidence

Hovering a process node in the tree SHALL show the process's full command line and its derived code-signing verdict without opening the detail panel. Command lines SHALL be rendered faithfully: an argument containing whitespace or a quote is quoted so argv boundaries stay visible. The verdict SHALL be derived from the code-signing fields the node carries and SHALL distinguish: unsigned (no code-signing block reported, or a block with no identity), invalid (a reported signature the kernel no longer considers valid), ad-hoc (the ad-hoc signing flag set), Developer ID with the team identifier (a non-empty team id), Apple platform (the platform-binary flag), and signed (a signing identity with none of the above). A fork-only node (a process that has not exec'd) SHALL show its command line without a verdict: it runs its parent's inherited image, and labeling it unsigned would be a false conviction. Nodes whose verdict is unsigned, invalid, or ad-hoc SHALL carry a visible marker in the graph, distinct from the alert styling and preserved while the node is search-highlighted. For an aggregated node, the hover SHALL state the group size and show the representative process's command line and verdict.

#### Scenario: Hovering a node shows the command line and verdict

- **GIVEN** a rendered process tree containing a Developer ID-signed process
- **WHEN** the operator hovers its node
- **THEN** a tooltip shows the process's full command line
- **AND** the verdict names Developer ID with the team identifier
- **AND** the detail panel does not open

#### Scenario: Unsigned and ad-hoc nodes are marked in the graph

- **GIVEN** a tree containing an unsigned process and an ad-hoc-signed process
- **WHEN** the tree renders
- **THEN** both nodes carry the evidence marker
- **AND** a platform-signed process's node does not

#### Scenario: Aggregated node hover describes the group

- **GIVEN** a tree containing an aggregated node collapsing several identical-path siblings
- **WHEN** the operator hovers it
- **THEN** the tooltip states the member count and shows the representative's command line and verdict

### Requirement: Fleet-wide connection and DNS search

The search page SHALL offer connection and DNS search modes alongside process search, selectable from the page and reflected in the URL so each mode is bookmarkable. Connection mode SHALL query the fleet-wide connection search endpoint for a remote address; DNS mode SHALL query the fleet-wide DNS search endpoint for a domain. Like process mode, each event mode SHALL open on the fleet's most recent events of that type and narrow to an exact remote address or domain once one is supplied, rather than sitting behind a prompt until an artifact is entered. Event results SHALL render as a table showing, per event, the time, the host (its enrollment hostname when known, else the host identifier), the originating process, and the mode-specific detail: for a connection the direction, protocol, and remote address with port; for a DNS query the queried domain, the query type, and the resolved addresses. As with process search, the page SHALL show, when more results remain, a control that loads and appends the next page, and SHALL let the operator narrow either mode to a single host. The page SHALL show the total number of matches for a filtered search; for the unfiltered recent-events listing (which reports no total) it SHALL show only the number of rows currently loaded.

#### Scenario: Connection mode lists fleet-wide connections to an address

- **GIVEN** the connection search endpoint returns matching connections across more than one host
- **WHEN** the operator opens the search page in connection mode with a remote address in the URL
- **THEN** the page shows a row per connection with the host, the process, and the remote address and port
- **AND** the page shows the total number of matches

#### Scenario: DNS mode lists fleet-wide lookups of a domain

- **GIVEN** the DNS search endpoint returns matching queries across more than one host
- **WHEN** the operator opens the search page in DNS mode with a domain in the URL
- **THEN** the page shows a row per query with the host, the process, the queried domain, the query type, and the resolved addresses

#### Scenario: An event mode opens on recent events

- **GIVEN** the search page is opened in connection or DNS mode with no artifact value in the URL
- **WHEN** the page renders
- **THEN** it issues a search with no artifact filter and lists the fleet's most recent events of that type

#### Scenario: Load more appends the next page of events

- **GIVEN** an event result set larger than one page, so the response carries a next cursor
- **WHEN** the operator activates the load-more control
- **THEN** the next page's events are appended to the table using the cursor
- **AND** when no cursor remains the load-more control is not shown

### Requirement: Network artifact search pivots

The process detail panel's network section SHALL offer a "search fleet" pivot on each remote address and on each DNS query name. Activating the remote-address pivot SHALL open the search page in connection mode pre-filtered to that address; activating the DNS pivot SHALL open the search page in DNS mode pre-filtered to that query name.

#### Scenario: Pivoting from a remote address searches connections fleet-wide

- **GIVEN** the process detail panel shows a network connection to a remote address
- **WHEN** the operator activates that connection's search pivot
- **THEN** the UI opens the search page in connection mode filtered to that remote address across all hosts

#### Scenario: Pivoting from a DNS query searches lookups fleet-wide

- **GIVEN** the process detail panel shows a DNS query for a domain
- **WHEN** the operator activates that query's search pivot
- **THEN** the UI opens the search page in DNS mode filtered to that domain across all hosts

### Requirement: Fleet-wide search page

The UI SHALL provide a search page, reachable from a navigation entry gated on the process-read action, that queries the fleet-wide process search endpoint. The page SHALL derive its active filters from the URL query string so it is bookmarkable and so a pivot is a link, and SHALL render the results as a table showing, per process, the fork time, the host (its enrollment hostname when known, else the host identifier), the process name, the parent, the command line, the user, the code-signing verdict, and the exit reason. The page SHALL present the active filters as removable chips and SHALL let the operator add a filter for host, path, hash, uid, or signing verdict. Because results are keyset-paginated, the page SHALL show the total number of matches and, when more results remain, a control that loads the next page and appends it rather than replacing the current rows. Activating a result row SHALL open that host's process tree anchored at the matching process.

#### Scenario: Search renders matches with a total and host names

- **GIVEN** the process search endpoint returns matching processes across more than one host
- **WHEN** the operator opens the search page with a filter in the URL
- **THEN** the page shows a row per match with the host's name, the command line, and the signing verdict
- **AND** the page shows the total number of matches

#### Scenario: Removing a chip drops that filter

- **GIVEN** the search page displayed with a path filter and a signing filter active as chips
- **WHEN** the operator removes the path chip
- **THEN** the path filter is dropped from the URL and the results reflect the remaining filters

#### Scenario: Load more appends the next page

- **GIVEN** a result set larger than one page, so the response carries a next cursor
- **WHEN** the operator activates the load-more control
- **THEN** the next page's rows are appended to the table using the cursor
- **AND** when no cursor remains the load-more control is not shown

#### Scenario: A result row opens the host tree at the process

- **GIVEN** the search results are displayed
- **WHEN** the operator activates a row
- **THEN** the UI navigates to that host's process tree anchored at the matching process's time

### Requirement: Host page search pivots

The process detail panel SHALL offer a "search all hosts" pivot next to each artifact the fleet-wide search can filter on: the path, the SHA-256 hash, the user, and the code-signing verdict. Activating a pivot SHALL open the search page pre-filtered by that artifact. Artifacts the endpoint cannot filter (the signing identity and team identifier) SHALL remain copy-only without a pivot, so no pivot leads to an unfilterable search.

#### Scenario: Pivoting from a hash searches the fleet

- **GIVEN** the process detail panel is displayed for a process with a SHA-256 hash
- **WHEN** the operator activates the hash's search pivot
- **THEN** the UI opens the search page filtered to that hash across all hosts

#### Scenario: Unfilterable artifacts have no pivot

- **GIVEN** the detail panel shows a signing identity and team identifier
- **WHEN** the panel renders
- **THEN** those rows offer copy but no search pivot

### Requirement: Host detail header

The host detail page SHALL open with an identity header leading with the enrollment hostname as the page title (falling back to the host identifier when no hostname is known) and an online/offline indicator derived from the host's last-seen time using the same 5-minute classification as the host list. The always-visible meta row SHALL carry the OS identity (product name, version, and build) and, only while the host is offline, the last-seen time; when the host is online the indicator already conveys liveness so the last-seen segment SHALL be omitted. The remaining reference facts (the raw host identifier with a one-click copy control, the agent version, the source IP, the event count, the exact last-seen time, and the enrollment date) SHALL be presented in a details disclosure opened from the header rather than inline, so the header stays focused on identity and status; the copy control SHALL sit with the labeled host identifier inside the disclosure, not beside the hostname. The header MUST load best-effort: a failed detail fetch degrades to the host identifier as the title and MUST NOT block the process tree from rendering.

#### Scenario: Header shows identity for an enrolled host

- **GIVEN** an enrolled host with a fresh inventory check-in that is currently online
- **WHEN** the operator opens the host's detail page
- **THEN** the title is the enrollment hostname, the online indicator is shown, and the meta row shows the OS identity
- **AND** the last-seen time is not shown in the meta row because the host is online
- **AND** the agent version, source IP, event count, enrollment date, and the raw host identifier with its copy control are available in the header's details disclosure rather than inline

#### Scenario: Header degrades when the detail fetch fails

- **GIVEN** the host detail endpoint returns an error
- **WHEN** the operator opens the host's detail page
- **THEN** the title falls back to the host identifier
- **AND** the process tree still renders

### Requirement: Graph and timeline cross-navigation

A timeline row SHALL link to its originating process in the graph: activating it switches to the graph view anchored at the event's time and selects the process that owned the event. A process node's detail panel SHALL offer a "show in timeline" action that switches to the timeline view and emphasizes that process's events. A timeline connection or DNS row SHALL offer the same fleet-wide "search" pivot on its remote address or query name that the process detail panel offers.

#### Scenario: A timeline row opens its process in the graph

- **GIVEN** the timeline view lists an event owned by a known process
- **WHEN** the operator activates the row's process link
- **THEN** the UI switches to the graph view anchored at the event time and selects that process

#### Scenario: A process node links to its timeline rows

- **GIVEN** the process detail panel is shown for a process in the graph view
- **WHEN** the operator activates "show in timeline"
- **THEN** the UI switches to the timeline view with that process's events emphasized

### Requirement: Inline MITRE technique tags

The UI SHALL surface an alert's MITRE ATT&CK technique identifiers inline where investigation happens, not only on the alert breadcrumb. An alerted process node's hover tooltip SHALL show the technique ids of that node's alerts. The process detail panel SHALL show, for each of the process's alerts, that alert's technique ids as badges that link to the rule's documentation page. A host-timeline row whose event triggered an alert SHALL show that alert's technique ids, also linked to the rule's documentation page. A node, panel entry, or row with no technique mapping SHALL show no technique tags.

#### Scenario: An alerted node tooltip shows its techniques

- **GIVEN** a process node has an alert that maps to one or more techniques
- **WHEN** the operator hovers the node
- **THEN** the tooltip shows those technique ids
- **AND** a node with no alert shows no technique tags

#### Scenario: The detail panel links alert techniques to the rule page

- **GIVEN** the detail panel is shown for a process with an alert that maps to a technique
- **WHEN** the panel renders the alert
- **THEN** the technique id is shown as a badge linking to that alert's rule documentation page

#### Scenario: A timeline row for a triggering event shows the technique

- **GIVEN** a host timeline row whose event id is among an alert's triggering events
- **WHEN** the timeline renders the row
- **THEN** the row shows that alert's technique ids linked to the rule documentation page
- **AND** a row whose event triggered no alert shows no technique tags

### Requirement: Host page time navigation

The host page SHALL present exactly one compact time control at rest, labeled with the active window ("Last 1 hour" for a relative window, a compact date-time span for an absolute one). Activating it SHALL open a popover offering relative quick-picks and an absolute from/to selection, either of which sets the window for every view on the page. The control SHALL include arrow affordances that shift the active window backward or forward by its own width, and a shifted window SHALL read as an absolute span. Arriving from an alert SHALL keep the existing anchored default (a wide window ending at the alert time).

The page SHALL render an activity histogram of process starts over the active window, and activating a histogram bucket SHALL narrow the active window to that bucket's span, reflected in the time control's label. The histogram SHALL come from the server-aggregated endpoint so it stays correct even when the rendered tree is truncated.

#### Scenario: One control at rest with relative and absolute selection

- **GIVEN** the host page is displayed
- **WHEN** the operator opens the time control and picks a relative quick-pick
- **THEN** the control's label names the relative window and the tree refetches for it
- **AND** picking an absolute from/to instead sets the window to that span and the label reads the span

#### Scenario: Shift arrows move the window by its width

- **GIVEN** an active one-hour window
- **WHEN** the operator activates the shift-back arrow
- **THEN** the active window becomes the previous hour as an absolute span
- **AND** the tree refetches for it

#### Scenario: Histogram bucket click narrows the window

- **GIVEN** the histogram shows a spike bucket
- **WHEN** the operator activates that bucket
- **THEN** the active window narrows to the bucket's span
- **AND** the time control's label reads the resulting absolute span

#### Scenario: Alert entry keeps its anchored window

- **GIVEN** the operator pivots from an alert
- **WHEN** the host page opens
- **THEN** the active window is the wide default ending at the alert's time, as before

### Requirement: Application control screen lists policies and their rules

The UI SHALL provide an Application Control section reachable from the primary navigation. The section SHALL list every policy in the deployment with its name, its rule count, its version, the number of host groups it is assigned to, and when it was last modified, and SHALL let the operator open a policy detail view.

The policy detail view SHALL show the policy's rules in a table carrying each rule's type, identifier, severity, custom message, and last-modified time, and SHALL offer per-row enable, disable, edit and delete actions through the operator-session-authenticated REST surface. The table SHALL be filterable by rule type, by enabled state, and by source, and by a free-text search matched against the identifier OR the comment. Each filter dimension SHALL be independent, so an unset dimension admits every rule.

#### Scenario: A fresh deployment shows the seeded default policy

- **GIVEN** a deployment with no operator-authored rules
- **WHEN** the operator opens Application Control
- **THEN** the policies list shows the seeded `Default` policy with a rule count of zero
- **AND** the row reports how many host groups the policy is assigned to

#### Scenario: The rules table filters independently on each dimension

- **GIVEN** a policy detail view listing rules of more than one type, state and source
- **WHEN** the operator sets one filter dimension and leaves the others unset
- **THEN** only rules matching that dimension are listed, and the unset dimensions admit every rule
- **AND** a free-text search matches a rule whose identifier OR whose comment contains the text

### Requirement: Add-rule modal validates the identifier for its type

The Application Control screen SHALL provide a modal for creating a rule. The modal SHALL offer a rule-type selector carrying every type the rule schema accepts (`CDHASH`, `BINARY`, `SIGNINGID`, `CERTIFICATE`, `TEAMID`, `PATH`), an identifier field, and optional custom-message, custom-URL, comment and severity controls.

The modal SHALL validate the identifier against the format the selected type requires before allowing submission, and SHALL surface a visible error naming the expected format when it does not match. Submission SHALL additionally be gated on a non-empty audit reason, so no rule reaches the deployment without one recorded.

#### Scenario: An identifier that does not match its type is refused

- **GIVEN** the modal is open with a rule type selected
- **WHEN** the operator enters an identifier that does not match that type's format
- **THEN** the modal refuses to submit and shows an error naming the format the type requires

#### Scenario: A valid rule is created with its reason recorded

- **GIVEN** the modal is open with a valid type, a valid identifier and a non-empty audit reason
- **WHEN** the operator submits
- **THEN** the rule is persisted against the policy through the app-control REST surface
- **AND** the audit reason is carried with the request

#### Scenario: Submission is blocked until an audit reason is entered

- **GIVEN** the modal is open with a valid type and a valid identifier
- **WHEN** the audit reason is empty
- **THEN** submission is unavailable until a non-empty reason is entered

### Requirement: Paste-many infers a rule type per line

The Application Control screen SHALL provide a flow that accepts a newline-delimited list of identifiers and infers a rule type for each line from the identifier's shape: 40 lowercase hex characters as `CDHASH`, 64 lowercase hex characters as `BINARY`, ten characters of `[A-Z0-9]` as `TEAMID`, a prefixed signing identity as `SIGNINGID`, and an absolute path as `PATH`.

A 64-character hex value is the SHA-256 of either a Mach-O binary or a leaf certificate, and the shape cannot distinguish them. The flow SHALL therefore mark such a line with a visible hint that it could also be a `CERTIFICATE`.

The operator SHALL be able to override the inferred type on any line before submitting. The flow SHALL NOT submit while any line has no resolved type, and SHALL be gated on a non-empty audit reason, so an ambiguous paste cannot be committed by accident.

#### Scenario: Mixed identifiers are inferred and can be overridden

- **GIVEN** the operator pastes a list containing a 40-hex value, a 64-hex value, a TeamID and an absolute path
- **WHEN** the flow parses the input
- **THEN** each line is shown with the rule type inferred from its shape
- **AND** the 64-hex line carries a visible hint that it could also be a `CERTIFICATE`
- **AND** the operator can change any line's type before submitting

#### Scenario: An unresolved line blocks the whole submission

- **GIVEN** a parsed paste in which at least one line has no resolved rule type
- **WHEN** the operator attempts to submit
- **THEN** submission is refused until every line has a type

### Requirement: The detection tuning Cost column reports the total cost

The detection tuning table's Cost column SHALL report the total wall time a rule's evaluations consumed over the window as its leading figure, and SHALL keep the mean per attempt as a secondary figure beside it. Sorting the column SHALL order by that total.

A mean alone does not answer which rule is worth tuning, because it carries no volume: a rule evaluated once at 4ms outranks a rule evaluated twenty-four times at 2.5ms, having cost a fourteenth as much. The total is the figure an operator is deciding against, and the mean stays because it separates a rule that is expensive on every attempt from one with a single bad batch.

The total SHALL be summed from the same stored per-day durations the mean is derived from, rather than reconstructed by multiplying the mean by the attempt count. The mean is an integer division, so the product drifts from the real total by up to one nanosecond per attempt, and the drift grows with exactly the attempt counts that make a rule worth looking at.

The worst case SHALL remain reachable from the cell without being its leading figure, and the undecided count SHALL continue to be shown only when it is not zero. The column's explanatory note SHALL name which figure is the total and which is the mean, since two durations in one cell are otherwise ambiguous.

The cell SHALL show the number of processes the rule abandoned, as a figure separate from the undecided count, and only when it is not zero. Undecided is waiting and abandoned is failing to decide at all, and an operator acts on them differently, so they SHALL NOT be summed into one figure. Where the server does not report abandons, the cell SHALL say nothing about them rather than show zero: a server that predates the figure has measured nothing, and a zero would state the one reassuring thing the data does not support.

#### Scenario: The cell leads with the total and keeps the mean

- **GIVEN** a rule evaluated 24 times over the window, averaging 2.5ms per attempt
- **WHEN** an operator opens the detection tuning view
- **THEN** the rule's Cost cell shows the total for the window as its leading figure
- **AND** it shows the mean per attempt as a secondary figure
- **AND** the worst single evaluation is reachable from the cell without being its leading figure

#### Scenario: Sorting by cost ranks by total rather than by mean

- **GIVEN** one rule evaluated once at a high mean and another evaluated many times at a lower mean, the second having consumed more time in total
- **WHEN** an operator sorts the table by Cost
- **THEN** the rule that consumed more time in total is ranked first

#### Scenario: The total is exact rather than derived from the rounded mean

- **GIVEN** a rule whose stored per-day durations do not divide evenly by its attempt count
- **WHEN** the Cost column reports its total for the window
- **THEN** the total equals the sum of the stored per-day durations
- **AND** it is not the product of the reported mean and the attempt count

#### Scenario: Abandoned evaluations are shown apart from undecided ones

- **GIVEN** a rule with both undecided and abandoned evaluations over the window
- **WHEN** an operator opens the detection tuning view
- **THEN** the rule's Cost cell shows the abandoned count and the undecided count as separate figures
- **AND** a rule whose server does not report abandons shows no abandoned figure, rather than zero

### Requirement: The detection tuning view presents the most recent load

The detection configuration view SHALL present the results of its most recent load, and SHALL discard the results of an earlier load that completes after it.

Loads overlap in practice: a mode or severity change reloads the view while an earlier load may still be in flight. An earlier response arriving later would otherwise replace newer data with older, with no error and nothing on screen to indicate it, leaving an operator reading a table that disagrees with the change they just made.

Being mounted is not the same question as being current, so a guard that only asks whether the view is still alive does not answer this: both responses pass it, and the slower one wins whichever was started first.

#### Scenario: An earlier load completing later does not replace newer data

- **GIVEN** two loads of the detection configuration view in flight, the earlier one returning different data from the later
- **WHEN** the earlier load completes after the later one has already been presented
- **THEN** the view still presents the later load's data
- **AND** the earlier load's data is not presented

### Requirement: The account menu names the session's role and sign-in method

The account menu dropdown SHALL name the roles the session carries, under the signed-in email, using the same label for a role that every other surface uses, and SHALL say when the session carries none. It SHALL name how the session was signed in: `SSO` for a session minted by any OIDC provider, and `break-glass` for a break-glass session. Neither SHALL appear on the always-visible trigger, which continues to conceal the signed-in identity until the menu is opened. When the session probe does not report the roles (a server that predates the field), the menu SHALL name no role rather than say the session carries none. When a denied request refetches the session, the menu SHALL name the roles that refetch returns.

#### Scenario: An SSO operator sees their role and sign-in method

- **GIVEN** an operator signed in through SSO with the senior analyst and auditor roles
- **WHEN** they open the account menu
- **THEN** it names both roles and says the session was signed in with SSO
- **AND** before it is opened, neither is shown

#### Scenario: A break-glass operator sees their role and sign-in method

- **GIVEN** an operator signed in through break-glass with the super admin role
- **WHEN** they open the account menu
- **THEN** it names the super admin role and says the session was signed in with break-glass

#### Scenario: A session whose roles are not reported names no role

- **GIVEN** a session probe that carries no roles field
- **WHEN** the operator opens the account menu
- **THEN** it names no role, and does not say the session carries none

#### Scenario: The named role follows a refetched session

- **GIVEN** an operator whose account menu names the senior analyst role
- **WHEN** a denied request refetches the session and the refetch reports the analyst role
- **THEN** the account menu names the analyst role

### Requirement: Application control rule controls follow their own permission

The application-control policy view SHALL hide a rule control from an operator whose permission set does not contain the action that control performs. Reading the page and changing a rule are separate permissions, so an operator who holds only the read action SHALL be offered no rule changes at all. Offering them is not a security hole, because the server refuses the call, but it costs the operator a dialog and an audit reason to be told what the page already knew.

Each control SHALL be gated on its own action rather than on a single writer permission. Promoting a rule to Protect, moving it back to Detect, editing it, and disabling or enabling it all change the rule through the same call, so one action gates them together; deleting a rule, adding one, and pasting many each have their own.

An operator offered no rule controls SHALL still see the rules. The view SHALL NOT present an actions column with nothing in it, and SHALL NOT instruct such an operator to use a control they cannot see.

Gating SHALL follow the permission set the server computed, and an absent permission set SHALL continue to render every control optimistically, because only the server can deny.

A permission that goes away while its dialog is open SHALL close that dialog. The refresh that hides a control has to reach the whole page: a dialog left open over a page that no longer offers it leaves the operator a submit button whose only remaining outcome is another denial.

#### Scenario: A control is hidden without its own permission

- **GIVEN** an operator whose permission set contains the application-control read action but not the action a given rule control performs
- **WHEN** the operator opens a policy that holds a rule
- **THEN** that control is not rendered

#### Scenario: A control is shown with its own permission

- **GIVEN** an operator whose permission set contains the action a given rule control performs
- **WHEN** the operator opens a policy that holds a rule
- **THEN** that control is rendered

#### Scenario: A read-only operator still sees the rules

- **GIVEN** an operator whose permission set contains only the application-control read action
- **WHEN** the operator opens a policy
- **THEN** the rules and their details are shown
- **AND** no actions column is rendered
- **AND** an empty policy does not tell the operator to add the first rule

#### Scenario: A dialog closes when its permission is revoked

- **GIVEN** an operator with a rule dialog open
- **WHEN** the permission that dialog's submit needs is revoked and the permission set refreshes
- **THEN** the dialog is closed
- **AND** the control that opened it is no longer shown

### Requirement: Rule forms require an enforcement choice

The application-control Add rule and Paste many dialogs SHALL ask for the rule's enforcement, Detect or Protect, and SHALL describe what each does: Detect blocks nothing and records the matches that run, noting that a Protect rule that also matches still blocks, and Protect blocks. Neither SHALL be preselected, and saving SHALL stay disabled until one is chosen, because the server requires it and either choice made by default is wrong for someone. Reopening a dialog SHALL clear the choice. A saved rule SHALL carry the enforcement chosen, applied to every row of a paste.

#### Scenario: Neither enforcement is preselected

- **GIVEN** an operator opening the Add rule dialog with a valid identifier and a reason entered
- **WHEN** no enforcement has been chosen
- **THEN** neither Detect nor Protect is selected and saving is disabled
- **AND** choosing one enables saving and the saved rule carries it
- **AND** reopening the dialog clears the choice

#### Scenario: A paste applies the chosen enforcement to every row

- **GIVEN** an operator previewing a paste of several identifiers with a reason entered
- **WHEN** they choose Detect and save
- **THEN** every rule in the bulk upsert carries `enforcement=DETECT`

### Requirement: The policy rules table shows each rule's enforcement

The application-control policy page SHALL show each rule's enforcement in its rules table, as Detect or Protect, so an operator reading the list can tell which rules block and which only record.

#### Scenario: A rule's enforcement is visible in the list

- **GIVEN** a policy with a Detect rule and a Protect rule
- **WHEN** an operator opens the policy page
- **THEN** each rule's row shows its enforcement

### Requirement: A Detect rule can be promoted with its impact in view

The policy page SHALL let an operator promote a Detect rule to Protect, and move a Protect rule back to Detect, from the rule's row. Either change SHALL ask for a reason before it is saved. For an operator who may read detection tuning, where the match counts are served, each Detect rule's row and its promote dialog SHALL state what the rule would have blocked in the counted window, as runs and hosts, or as nothing recorded rather than as zero, and SHALL link to the rule's monitor records. For an operator who may not, the figure SHALL be left out rather than shown as zero. The monitor-records page for an application-control rule SHALL explain its records as executables that ran while the rule was in Detect mode, which it would have blocked.

#### Scenario: Promoting shows what the rule would have blocked

- **GIVEN** a Detect rule with counted would-block matches, and an operator who may read detection tuning
- **WHEN** the operator opens the policy page and promotes the rule
- **THEN** the row and the dialog state how many runs on how many hosts the rule would have blocked, linking to its records
- **AND** saving with a reason changes the rule's enforcement to Protect

#### Scenario: Without access to match counts the figure is left out

- **GIVEN** an operator who may not read detection tuning
- **WHEN** they open a policy page with a Detect rule
- **THEN** the rule can still be promoted and no would-block figure is shown

#### Scenario: App-control records read as would-block runs

- **GIVEN** the monitor-records page for an application-control rule
- **WHEN** it loads
- **THEN** it explains the records as executables the rule would have blocked in Detect mode

### Requirement: Reachable destinations are edited in containment settings

Admin settings SHALL include a Containment section that shows the reachable-address set a contained host may still reach on top of containment's own lifeline, the number of destinations used out of the allowed number, and when and by whom the set was last saved, naming the person or service account rather than a principal id. It SHALL also report how many hosts are contained or being contained, so an operator sees what a change reaches; when that count cannot be read, the section SHALL say so rather than report a count it does not have. An operator with `containment_config.write` SHALL be able to edit a draft of the whole set, and saving it SHALL require a reason and SHALL replace the set through `PUT /api/v1/containment/reachable-addresses`. Because the write is gated on a recent authentication, a save SHALL prompt for reauthentication and retry on success. The server SHALL remain the only validator of a destination: when it refuses the set, the section SHALL show the server's message and keep the draft. A save SHALL name the version the draft started from, and when the server refuses it because the set has changed since, the section SHALL say so, keep the draft, and offer to load the latest set. A contained host's page SHALL say how many destinations it can still reach when the set holds any, alongside rather than instead of any caveat about name filtering, and SHALL say nothing when the set is empty, the host is not contained, or the set cannot be read.

#### Scenario: The console shows the destinations and who they reach

- **GIVEN** a stored set with two destinations, and hosts that are contained
- **WHEN** an operator opens Containment settings
- **THEN** the section lists each destination with the port and transport it allows and the name the operator gave it
- **AND** it reports the destinations used out of the allowed number, how many hosts are contained or being contained, and when the set was last saved and by whom, named rather than given as a principal id
- **AND** when that name cannot be resolved, because the account was deleted, it shows the principal id rather than nothing

#### Scenario: A count that cannot be read is not reported as a number

- **GIVEN** a stored set, and a containment list the server will not serve
- **WHEN** an operator opens Containment settings
- **THEN** the section says how many hosts the set reaches could not be read
- **AND** the set is still listed and still editable

#### Scenario: A reader cannot change the destinations

- **GIVEN** an operator with `containment_config.read` and without `containment_config.write`
- **WHEN** they open Containment settings
- **THEN** the section lists the destinations with no remove, add, discard or save controls
- **AND** they can reach it through the console's own navigation, which offers the settings area to an operator who can open any section of it rather than only to one who can manage single sign-on

#### Scenario: An operator saves changed destinations with a reason

- **GIVEN** an operator with `containment_config.write` who removes one destination and adds another
- **WHEN** they save and give a reason
- **THEN** the whole edited set, the reason and the version the draft started from are sent in one replace request, and nothing is sent before the reason is given
- **AND** the section reports the version saved, and that a host contained from now on gets it with its containment while a host already contained gets it within minutes

#### Scenario: A refused destination is shown and the draft kept

- **GIVEN** a draft holding a destination the server refuses as too broad
- **WHEN** the operator saves it
- **THEN** the section shows the server's refusal, naming which rule was broken and which entry broke it
- **AND** the reason prompt is dismissed, because the refusal and the entry to fix are both on the page behind it
- **AND** the draft is kept for the operator to fix, and editing it clears the message

#### Scenario: A contained host says what it can still reach

- **GIVEN** a contained host, and a reachable set holding at least one destination
- **WHEN** an operator holding `containment_config.read` opens the host's page
- **THEN** the host says how many destinations it can still reach on top of its connection to the EDR server, and where to change them
- **AND** it says this alongside any caveat about name filtering rather than instead of it, because both are reasons the host is not fully cut off
- **AND** it says nothing when the set is empty, when the host is not contained yet, or when the set cannot be read, so a host that reads as fully cut off is one that is

#### Scenario: A save of an outdated set is refused

- **GIVEN** an operator editing the set loaded at one version, and another operator who has since saved a change
- **WHEN** the first operator saves
- **THEN** the server refuses it and the section says someone changed the destinations after the page loaded them
- **AND** the draft is kept, and loading the latest destinations on request replaces the draft with the other operator's set

### Requirement: Long exclusion values wrap within a capped Value column

The detection tuning view's exclusion table SHALL cap the width at which an exclusion value is laid out, and a value longer than the cap SHALL wrap onto further lines inside the Value column rather than widen the table. The column is that cap plus the table's ordinary cell padding. An exclusion value is commonly a path or glob with no spaces, so without a cap a single long value sets the table's width and pushes the Reason, Expires and Created by columns out of view.

A value SHALL be laid out as wide as it is up to the cap, so a long value wraps at the cap rather than well short of it. A value is not truncated: every character stays visible, because the end of a glob is the part that names what is trusted.

#### Scenario: A long value wraps at the cap

- **GIVEN** an exclusion whose value is a path glob with no spaces, longer than the cap
- **WHEN** the detection tuning view renders the exclusion table at a 1280px-wide viewport
- **THEN** the value is laid out at the cap width and spans more than one line
- **AND** the table does not scroll horizontally

### Requirement: Monitor records are reachable from the Observed count

The detection-tuning view SHALL offer, beside each rule's Observed count, a way to open that rule's monitor records. The count tells an operator how often a rule matched, and the records show what it matched, which is what promoting a rule turns on. A rule with no recorded matches, or whose counts could not be read, SHALL NOT offer the link, because it would open onto records the count gives no reason to expect.

A rule's detail view SHALL offer the same destination for a rule running in monitor mode, to any operator who may open that view. The records and the rule detail are gated on the same action, while detection tuning is gated on another that the investigating role does not hold, so without this the records are readable and unreachable for that role. This entry point SHALL NOT carry the Observed count's "only when matches were recorded" condition, because that condition is derived from the match counts, which are served behind the detection-tuning action and are not available here; the records view states its own empty case instead. It SHALL be offered only where the mode in force was actually resolved: a response that cannot report the mode in force reports the rule's own declaration, and a rule declaring monitor may be disabled by a setting that response knows nothing about, so offering its records there would contradict the view beside them.

The records view SHALL list the rule's monitor records newest first, each opening the same investigation surface an alert opens. It SHALL state that monitor records are not alerts, and SHALL explain that records collapse repeat matches on the same process and are kept on their own retention window, so there can be fewer records than the Observed count. Where the two numbers meet, an unexplained difference reads as lost data.

A monitor record's investigation surface SHALL NOT offer triage controls, because a monitor record has no lifecycle and the server refuses a status change on one. It SHALL say that it is a monitor record where those controls would be, and its way back SHALL lead to the rule's monitor records rather than to the alert queue, which does not list it.

#### Scenario: An operator opens the records behind a count

- **GIVEN** a rule with an Observed count on the detection-tuning view
- **WHEN** the operator follows its records link
- **THEN** the view lists that rule's monitor records, newest first, each linking to its investigation surface
- **AND** a rule that has no count, or whose counts could not be read, offers no records link

#### Scenario: A monitor rule offers its records from its own page

- **GIVEN** an operator holding `alert.read` and not `detection_config.read`
- **WHEN** they open the detail of a rule running in monitor mode
- **THEN** that rule's monitor records are offered from the detail view
- **AND** a rule that alerts, or that is disabled, offers no records link
- **AND** a rule whose mode in force the server cannot report offers no records link

#### Scenario: The records view explains why it can show fewer than the count

- **GIVEN** the monitor records view for a rule
- **WHEN** it renders
- **THEN** it states that the records are not alerts, and that repeat matches on one process collapse and records are kept on their own retention window, so there can be fewer records than the count

#### Scenario: A monitor record offers no triage

- **GIVEN** a monitor record opened on its investigation surface
- **WHEN** the surface renders
- **THEN** no acknowledge, resolve, or reopen control is offered, and the record is labelled as a monitor record
- **AND** its way back leads to its rule's monitor records

### Requirement: Host network containment in the console

The host page header SHALL show where the host's network containment stands: Containing while a containment has not been confirmed by the host, Contained once it has, Containment failed when the host reported it could not apply it, Releasing and Release failed likewise for a release, and nothing for a host that is not contained. While a containment or release is on its way the page SHALL re-read the state until the host confirms or fails it, and SHALL NOT poll otherwise. An operator holding `host.isolate` SHALL be offered Contain host on a host that is not contained and Release host on a contained one; the action SHALL ask for a reason (required, at most 1024 characters) in a confirmation that says what containment does before it is sent, and SHALL go through the reauthentication prompt when the session needs a recent authentication. An operator without `host.isolate` SHALL see the state without the action. The host list SHALL show the same badge on each host that has one. For a contained host whose live health says its DNS proxy may not be restricting names, the header SHALL say so, and SHALL make the explanation reachable by keyboard rather than on hover alone. It SHALL say only as much as its evidence supports: a host reporting the proxy switched off is stated as such, while the server having seen no DNS capture arrive during otherwise ordinary reporting SHALL be put as what it is, evidence that names may not be restricted, since the server grades that inference degraded rather than a fault because a skewed clock or an ingest backlog explain silence too. Where both are present the host's own report SHALL be preferred, being the definite one. It SHALL be read from the host's health rather than from the containment command's result, which is fixed once that command completes and so cannot reflect a proxy that stopped afterwards. A host whose health has not been read SHALL NOT be shown as unfiltered, and neither SHALL a host whose containment is still on its way, which is not yet contained. A proxy reported stopped by a fault SHALL NOT be repeated here, since the health section reports it as the fault it is.

#### Scenario: A contained host whose names are not filtered says so

- **GIVEN** a contained host whose health says its DNS proxy is disabled
- **WHEN** an operator opens its page
- **THEN** the header says its DNS is restricted by destination only, and the explanation can be reached with a keyboard
- **AND** a host whose only evidence is the server having seen no DNS capture is told that instead, as something that may be so rather than as a finding
- **AND** a host whose proxy is capturing, whose health is unread, or whose containment is still on its way says nothing of the kind

#### Scenario: An operator contains a host from its page

- **GIVEN** an operator holding `host.isolate` on the page of a host that is not contained
- **WHEN** they choose Contain host, give a reason and confirm
- **THEN** the containment is requested with that reason, the header shows Containing, and it shows Contained once the host confirms it

#### Scenario: A contained host can be released

- **GIVEN** an operator holding `host.isolate` on the page of a contained host
- **WHEN** they choose Release host, give a reason and confirm
- **THEN** the release is requested with that reason and the header shows Releasing

#### Scenario: Without host.isolate the state is shown and the action is not

- **GIVEN** an operator without `host.isolate` on the page of a contained host
- **WHEN** the page loads
- **THEN** the header shows Contained and offers neither Contain host nor Release host

#### Scenario: The host list marks hosts under containment

- **GIVEN** a contained host, a host whose containment is on its way, and a released host
- **WHEN** the operator opens the hosts page
- **THEN** the first shows Contained, the second Containing, and the released host shows no containment badge

### Requirement: Rules can be written in the console

An operator with `rule_content.write` SHALL be able to create a rule, edit and delete a rule the deployment wrote, and roll back the shipped rules, without leaving the web UI. An operator without `rule_content.write` SHALL NOT be offered any of these. A rule the server reports as shipped SHALL NOT be opened for editing, however its editor is reached, since shipped rules are tuned rather than rewritten.

Before a rule is saved, the UI SHALL show whether its document is valid, as answered by the server's dry run, and SHALL present a refusal as the rule's problem in the loader's own words. The dry run judges the document alone, so the UI SHALL NOT claim a passing check means the deployment will load the rule: a conflict with the deployment's other rules is decided on save, and a refusal then SHALL also be shown in the loader's words. Saving SHALL require a passing check of the content being saved, so an edit made after a check SHALL require a new check before it can be saved, a check that answers after such an edit SHALL NOT count, and a save refused because the rules changed meanwhile SHALL require a new check too.

Every change SHALL require a reason, recorded with the change. A newly created rule SHALL be marked, at the point of creation, as raising no alert until it is promoted, with the way to promote it. Because the server applies stored rules only when it next reloads them, the UI SHALL say so after a change, and the page a create opens SHALL wait for the new rule to be loaded rather than report it as unknown.

The UI SHALL report whether the deployment runs the shipped rules the running build carries, and which rules differ when it does not. A rollback SHALL name any shipped rule it did not restore.

#### Scenario: An operator creates a rule with a reason

- **GIVEN** an operator with `rule_content.write` on the new rule page
- **WHEN** they enter an identifier and a document that passes the check, save it, and give a reason
- **THEN** the document is stored under that identifier with that reason, and the rule's page opens

#### Scenario: A new rule's page waits for the server to load it

- **GIVEN** an operator who has just created a rule the server has not yet reloaded
- **WHEN** the rule's page opens
- **THEN** it says it is waiting for the server to load the rule, and shows the rule once the server serves it
- **AND** it calls the rule unknown only after a reload should have happened

#### Scenario: An invalid rule is explained before anything is written

- **GIVEN** a document the loader refuses
- **WHEN** the operator checks it
- **THEN** the loader's reason is shown as the rule's problem
- **AND** the document cannot be saved

#### Scenario: A shipped rule is not opened for editing

- **GIVEN** an operator with `rule_content.write`
- **WHEN** they open the editor of a rule the server reports as shipped, for example by typing its address
- **THEN** the editor does not load the rule's document and says the rule is tuned in Detection tuning instead

#### Scenario: A new rule says it will not alert until promoted

- **GIVEN** an operator creating a rule
- **WHEN** the new rule page renders
- **THEN** it says the rule runs in monitor mode until promoted, and links to where rules are promoted

#### Scenario: An operator deletes a rule with a reason

- **GIVEN** an operator with `rule_content.write` on the page of a rule the deployment wrote
- **WHEN** they delete it and give a reason
- **THEN** the document is deleted with that reason
- **AND** a shipped rule's page offers no edit or delete, and neither does any page for an operator without `rule_content.write`

#### Scenario: An operator rolls back the shipped rules with a reason

- **GIVEN** an operator with `rule_content.write` and a previous set of shipped rules to return to
- **WHEN** they roll back and give a reason
- **THEN** the previous set is restored with that reason, and any shipped rule not restored is named

### Requirement: The rule catalogue is browsable

The web UI SHALL offer a catalogue of every rule the deployment runs, reachable from the top navigation for an operator with `rule_content.read`. An operator cannot judge or change what a deployment detects without first being able to see it, and a rule page reachable only by deep link from an alert does not let them.

Each catalogue entry SHALL show the rule's name, identifier, severity, and the mode it runs in, and SHALL say whether that mode was set by an operator. Each entry SHALL say whether the rule shipped with the product or was written on this deployment, and a shipped rule SHALL credit its author where the server reports one. That distinction SHALL come from the provenance the server reports, not from a document's path.

A rule's page SHALL show the rule document it is loaded from, as written, to an operator with `rule_content.read`. A rule built into the server is not loaded from a stored rule document, so its page SHALL say so and SHALL show the rule file the server renders for it, including the values it reads under `x-engine.params`, without offering to edit it. Whichever document a rule page shows SHALL be downloadable from that page. An operator without `rule_content.read` SHALL NOT be offered the document.

#### Scenario: An operator browses the rules the deployment runs

- **GIVEN** an operator with `rule_content.read`
- **WHEN** they open the rule catalogue from the top navigation
- **THEN** every rule the deployment runs is listed with its name, identifier, severity, and mode in force, each linking to its rule page
- **AND** a mode an operator set is marked as set

#### Scenario: The catalogue distinguishes shipped rules from the deployment's own

- **GIVEN** a deployment running shipped rules and rules written on it
- **WHEN** the catalogue renders
- **THEN** each rule is marked as shipped or as the deployment's own, with a shipped rule's author credited
- **AND** the operator can narrow the list to either

#### Scenario: An operator reads a rule as written

- **GIVEN** an operator with `rule_content.read` on the page of a rule loaded from a rule document
- **WHEN** the page renders
- **THEN** it shows that document verbatim with its path
- **AND** a built-in rule's page says it is built in and shows its rendered rule file, parameters included, with no edit action, and an operator without `rule_content.read` is offered none
- **AND** either document can be downloaded from the page

### Requirement: Watched file paths are edited in detection tuning

The Detection tuning page SHALL include a Watched file paths section that shows the stored watched-path set, the paths every host always watches, how many of the allowed paths the set uses, and when and by whom it was last saved. An operator with `detection_config.write` SHALL be able to edit a draft of the whole set, and saving it SHALL require a reason and SHALL replace the set through `PUT /api/v1/detection-config/watched-paths`. After a save the section SHALL report how many enrolled hosts the set was queued for. The server SHALL remain the only validator of a path: when it refuses the set, the section SHALL show the server's message and keep the draft. A save SHALL name the version the draft started from, and when the server refuses it because the set has changed since, the section SHALL say so, keep the draft, and offer to load the latest set.

#### Scenario: The console shows the set and what is always watched

- **GIVEN** a stored set with two paths, saved by an operator
- **WHEN** an operator opens Detection tuning
- **THEN** the Watched file paths section lists both paths with whether each covers one file or everything under it
- **AND** it names the paths every host always watches, the number of paths used out of the allowed number, and when and by whom the set was last saved

#### Scenario: A reader cannot change the set

- **GIVEN** an operator with `detection_config.read` and without `detection_config.write`
- **WHEN** they open Detection tuning
- **THEN** the section lists the set with no remove, add, discard or save controls

#### Scenario: An operator saves a changed set with a reason

- **GIVEN** an operator with `detection_config.write` who removes one path and adds another
- **WHEN** they save and give a reason
- **THEN** the whole edited set and the reason are sent in one replace request, and nothing is sent before the reason is given
- **AND** the section reports the saved version and how many of the enrolled hosts the set was queued for, saying the rest receive it within minutes when some could not be queued

#### Scenario: A push that reached no host is called out

- **GIVEN** a save the server stored but could not push because it could not list the enrolled hosts
- **WHEN** the save completes
- **THEN** the section warns that the set was saved but not sent, rather than reporting it as queued for no hosts

#### Scenario: A refused set is shown and the draft kept

- **GIVEN** a draft holding a path the server refuses
- **WHEN** the operator saves it
- **THEN** the section shows the server's refusal message as written
- **AND** the draft is kept for the operator to fix, and editing it clears the message

#### Scenario: A save of an outdated set is refused

- **GIVEN** an operator editing the set loaded at one version, and another operator who has since saved a change
- **WHEN** the first operator saves
- **THEN** the save names the version the draft started from, the server refuses it, and the section says someone changed the watched paths after the page loaded them
- **AND** the draft is kept, and loading the latest set on request replaces the draft with the other operator's set

### Requirement: Coverage is read beside the rules it is computed from

The rule catalogue and the coverage view SHALL be presented as two surfaces of one section, each reachable from the other without returning to the top navigation. The coverage layer is computed entirely from the registered rules and names them on every technique row, so an operator reading either is reading about the same corpus; presenting them as separate destinations asks them to know that already.

Both surfaces SHALL be reached on the same authorization, because a section whose surfaces answer to different actions would show an operator a way to a page that then refuses them.

The coverage surface SHALL keep its own path rather than becoming a path below the catalogue's. A fixed segment below the catalogue would rank above the identifier a rule's detail is read at, so a rule whose identifier matched that segment could not be reached at all, and every link already written to the coverage path would have to be rewritten to keep working.

#### Scenario: Each surface offers the other

- **GIVEN** an operator on either the rule catalogue or the coverage view
- **WHEN** the surface renders
- **THEN** it offers both surfaces of the section
- **AND** marks the one being read

#### Scenario: A rule identifier is not shadowed by the coverage surface

- **GIVEN** a rule whose identifier is the word the coverage surface is named by
- **WHEN** an operator opens that rule's detail
- **THEN** the rule's detail is shown rather than the coverage view

### Requirement: Coverage reports what is not covered

The coverage view SHALL report the techniques no rule covers, not only the ones some rule does. A view built from the covered set alone can state a count and not a fraction: a reader learns how many techniques are covered and cannot learn how many there were to cover, which is the number that says whether the deployment is well covered or barely started.

A technique SHALL be counted as in scope only when ATT&CK records it for the platform the product watches. The enterprise matrix is mostly techniques that cannot be run against this estate, and counting them as missing would bury the ones that can under them. A technique ATT&CK records no platform for SHALL be treated as in scope, because an absent list is a fact about the published bundle rather than evidence the technique does not apply, and dropping it would hide a gap on the strength of missing data.

The uncovered techniques SHALL be listed, grouped the same way the covered ones are, so the two are read as two halves of one matrix rather than as two different pages.

An uncovered technique SHALL offer to be answered: an operator authorized to write rules SHALL be offered a way to open the authoring surface with that technique already named, so closing the gap does not depend on them carrying the identifier there themselves. An operator not so authorized SHALL still be shown the gap, which is the part they can act on by asking someone who is.

Where a technique identifier is carried to the authoring surface, it SHALL be accepted only in ATT&CK's own form. It arrives as a request parameter, which anything can write, and it is placed into a document the rule loader parses.

#### Scenario: The view states how much is not covered

- **GIVEN** a deployment whose rules cover some of the techniques in scope
- **WHEN** an operator reads the coverage view
- **THEN** it reports how many in-scope techniques no rule covers
- **AND** how many techniques are in scope

#### Scenario: Techniques off the platform are not counted as gaps

- **GIVEN** a technique ATT&CK does not record for the platform the product watches
- **WHEN** the uncovered techniques are counted and listed
- **THEN** that technique is neither counted nor listed

#### Scenario: A gap offers the rule that would close it

- **GIVEN** an operator authorized to write rules, reading an uncovered technique
- **WHEN** they follow the offer to write one
- **THEN** the authoring surface opens with that technique already named in the document

#### Scenario: A gap is shown to an operator who cannot write rules

- **GIVEN** an operator not authorized to write rules
- **WHEN** they read the uncovered techniques
- **THEN** the techniques are listed
- **AND** no offer to write a rule is made

#### Scenario: A technique identifier that is not one is refused

- **GIVEN** a request to the authoring surface carrying a technique identifier that is not in ATT&CK's form
- **WHEN** the starting document is prepared
- **THEN** the identifier is not placed into it

### Requirement: The process graph says when its window predates retention

The process graph SHALL tell the operator when the window it shows starts before the moment the server reports process records are retained from: that processes from earlier in the window are missing unless an alert references them, and that the event timeline is kept separately. It SHALL say nothing when the window is inside retention or the server reports no boundary.

#### Scenario: An old window is labelled as aged out

- **GIVEN** a process graph whose window starts before the server's retention boundary
- **WHEN** the graph loads
- **THEN** a notice says process records from before the boundary have been deleted
- **AND** no notice appears for a window inside retention or when no boundary is reported

### Requirement: Activity tabs

Process detail and the session view SHALL show what their scope touched in Files, Network and DNS tabs, each with its totals and a list naming the process behind each entry. Process detail SHALL switch between the process alone and its whole subtree. The tabs SHALL say when a list was cut and when the scope reached only part of its processes, or none.

#### Scenario: A session's network tab lists every destination with its process

- **GIVEN** an agent session whose processes connected to destinations
- **WHEN** the operator opens the session's activity
- **THEN** the Network tab states the connection and destination totals and lists every destination with the process that made each connection

#### Scenario: A process's activity switches between it and its subtree

- **GIVEN** a process's detail
- **WHEN** the operator opens its activity, then switches to the whole subtree
- **THEN** the activity is first read for the process alone, then for it and its descendants

#### Scenario: The tabs say how much of the scope they reflect

- **GIVEN** an activity read whose scope matched no stored process, matched processes none of which carry a generation, was truncated, or left some processes unmatched
- **WHEN** the tabs render
- **THEN** each case is stated in its own words, and a scope read in full carries no such statement

### Requirement: Agent file activity views

The activity view's Files tab SHALL list an AI agent's file operations with the process behind each, marking a rolled-up row as a directory and everything below it. The host timeline SHALL offer a Files class whose rows name the process by pid and spell out the operation, its path, a rename's source, and how many operations a row folds.

#### Scenario: The Files tab lists an agent's edits

- **GIVEN** a session whose activity holds a file modified four times and a rolled-up directory of created files
- **WHEN** the Files tab is opened
- **THEN** the file is listed as `modify` with a count of 4
- **AND** the directory is listed as `create`, marked as covering everything below it

#### Scenario: The timeline shows an agent's file activity

- **GIVEN** a host timeline holding agent file activity
- **WHEN** it is shown, or narrowed with the Files chip
- **THEN** each row spells out its operation and path, a rename with its source and a folded row with its count
- **AND** the process column names the pid rather than the file

### Requirement: Agent own processes view

The Processes view SHALL count the processes it lists below the agent, the internal ones only when shown, and offer a toggle with their count listing the processes the agent ran for itself under it, in fork order among the session's, each marked internal. They SHALL be hidden until asked for, and the toggle SHALL be absent when there are none.

#### Scenario: The agent's own processes are counted and listed on request

- **GIVEN** a session whose agent ran a plugin scan and a shell snapshot with a child
- **WHEN** the operator opens the Processes view, then turns the toggle on
- **THEN** the summary reads "1 process" and the toggle "Show internal processes (3)", none listed; then "4 processes", with all 3 under the agent marked "internal" and the command not

### Requirement: Forked session lineage

The agent session view SHALL link a forked session to the session it was forked from, and a session to the sessions forked from it, under the session header. It SHALL show neither when the session has no lineage or the lineage read fails.

#### Scenario: A forked session links to its parent and its forks

- **GIVEN** a session forked from another and itself forked twice
- **WHEN** the operator opens it
- **THEN** the view shows "Forked from" linking the parent's view and "Forked into" linking each fork's view

### Requirement: AI agent session view

The UI SHALL offer a view of one AI agent session listing its processes in the order its commands ran, one group per command the agent ran. Each group SHALL be labelled with that command and SHALL contain every process it started, including a daemon it backgrounded. The shells that run a command SHALL be hidden unless the operator asks to see them. Each process SHALL open in its host's process graph.

#### Scenario: Tool calls are labelled with the command the agent ran

- **GIVEN** a Claude Code session whose Bash tool calls ran `ls /private/tmp | head -3`, `(sleep 47 &)`, `nohup sleep 48 >/dev/null 2>&1 &`, `env -i /bin/echo qa1280` and `/bin/sh -c "sleep 1; echo qa1280-done"`, each in Claude Code's `zsh -c` wrapper script
- **WHEN** the operator opens the session's view
- **THEN** it lists five groups in that order, each labelled with that command as the agent wrote it, quotes included

#### Scenario: A daemon the agent started stays in its tool call

- **GIVEN** a tool call that backgrounded a process from a subshell, so the process outlived the call and was reparented to launchd
- **WHEN** the operator opens the session's view
- **THEN** the backgrounded process is listed inside that tool call's group, not as a separate group or outside the session

#### Scenario: Shell plumbing is hidden unless verbose

- **GIVEN** a tool call run in the agent's wrapper shell, whose subshell forked a copy of that shell
- **WHEN** the operator opens the session's view
- **THEN** the group lists the commands the call ran, without the wrapper shell or the shell copy
- **AND** turning on "Show shell plumbing" lists them in their place

### Requirement: AI agent session view badges

The session view SHALL read its header from the session's record and SHALL say when the session began before the retention cutoff. It SHALL badge each alert on the process it was raised on and on its command, and SHALL never hide such a process as shell plumbing. It SHALL badge a process that runs as a different user from its creator, and SHALL credit each alert's rule author beside it. A session of more than 10 commands SHALL open with only its alerted commands expanded.

#### Scenario: The header reads the session's record

- **GIVEN** a session whose record names its agent pid and project
- **WHEN** the operator opens the session's view
- **THEN** the header shows the agent pid and the record's project

#### Scenario: Retention is reported when the session began before it

- **GIVEN** a session first seen before the retention cutoff the process read reports
- **WHEN** the operator opens the session's view
- **THEN** it says the session began before the cutoff and that processes finished before then have been removed
- **AND** a session first seen after the cutoff carries no such notice

#### Scenario: Alerts are badged where they were raised

- **GIVEN** a critical alert raised on a process of a session's first tool call
- **WHEN** the operator opens the session's view
- **THEN** the process carries the alert's badge, linking to the alert
- **AND** the command's header carries "1 alert" in the critical style

#### Scenario: An alerted process is never hidden as plumbing

- **GIVEN** an alert raised on a tool call's wrapper shell
- **WHEN** the operator opens the session's view with shell plumbing hidden
- **THEN** the wrapper shell is listed with its alert, and its commands under it

#### Scenario: A long session opens on its alerts

- **GIVEN** a session of 11 tool calls with an alert in the seventh
- **WHEN** the operator opens the session's view
- **THEN** only the seventh call is expanded

#### Scenario: A privilege change is badged

- **GIVEN** a tool call that ran `sudo id`, where setuid `sudo` runs as root under the agent's uid-501 shell and `id` runs as root under `sudo`
- **WHEN** the operator opens the session's view
- **THEN** `sudo` carries a "runs as root" badge and `id`, which runs as the same user as its creator, carries none

### Requirement: AI agent session view navigation

The session view SHALL fold identical processes under one creator that started nothing, changed no privilege and carry no alert into one row with their count and time span, and SHALL NOT fold when its read left processes or alerts out. It SHALL list at most 20 rows per list until asked for more, except rows holding a search hit or an alert. A search SHALL expand the calls it finds something in and count the matches per call. Selecting a process SHALL open its detail beside the session.

#### Scenario: Identical processes are folded

- **GIVEN** a tool call that ran `wc -l f` three times
- **WHEN** the operator opens the session's view
- **THEN** one row lists `wc -l f` with "×3" and the span from its first to its last fork

#### Scenario: Runs that ended differently are not folded together

- **GIVEN** a tool call that ran `wc -l f` four times, one of which exited 1
- **WHEN** the operator opens the session's view
- **THEN** the three runs that exited 0 fold into one row that says so, and the failed run is its own row

#### Scenario: Nothing is folded when the read is incomplete

- **GIVEN** a session whose process read was truncated, whose alerts could not all be read, or that began before the retention cutoff
- **WHEN** the operator opens the session's view
- **THEN** identical processes are listed one per row

#### Scenario: A long list shows more on request

- **GIVEN** a tool call that ran 25 different commands
- **WHEN** the operator opens the session's view
- **THEN** the call lists 20 of them and a control to show the other 5
- **AND** a search that matches one of the other 5 lists it without the control

#### Scenario: Search expands to what it finds

- **GIVEN** a session of 11 tool calls, all collapsed, one of which ran `echo 7`
- **WHEN** the operator searches for `echo 7`
- **THEN** that call expands, says "1 match", and highlights the matching row, while the others stay collapsed

#### Scenario: A process opens its detail beside the session

- **GIVEN** the session's view
- **WHEN** the operator selects a process
- **THEN** its detail opens beside the session, with a link to it in its host's graph
- **AND** its "Show in timeline" link opens the host's timeline on a window that includes its last observed activity

### Requirement: Tool calls beside their processes

The session view SHALL pair each group an agent's wrapper shell started with the Bash call that ran its command, taking the nearest unclaimed call of the group's user made before the group started, and SHALL show that call's description and `tool_use_id`. Groups whose candidate calls share one time SHALL be marked as one of several identical calls, naming them, and not paired.

#### Scenario: Each Bash group shows its tool call

- **GIVEN** a session whose transcript recorded a Bash call with a description
- **WHEN** the session view lists the group its shell started
- **THEN** the group shows the call's description and `tool_use_id`

#### Scenario: Repeated identical commands pair in order

- **GIVEN** a session that ran `ls`, then `pwd`, then `ls` as three Bash calls
- **WHEN** the session view pairs its groups
- **THEN** the first `ls` group shows the first `ls` call and the second shows the second

#### Scenario: Calls that cannot be told apart are marked ambiguous

- **GIVEN** two identical Bash calls the agent made in one turn, so with one time
- **WHEN** the session view lists their groups
- **THEN** each group says it is one of two identical calls made at once, naming both, and neither is paired

#### Scenario: Another user's transcript cannot label a session

- **GIVEN** another user wrote a line naming this session and the same command into a transcript of their own
- **WHEN** the session view pairs the group the session's user ran
- **THEN** the group shows its own user's call, and the forged call labels nothing

### Requirement: Observed commands and reported tool calls are named apart

The session view SHALL name its lens of observed process groups Commands, one group per command the agent ran. A tool call it shows from the agent's transcript, paired with a command or listed as one of several identical calls, SHALL be labelled as reported by the agent.

#### Scenario: A reported tool call is labelled as the agent's

- **GIVEN** a session with three commands, the first paired with a reported Bash call, the second matching two identical calls, and the third matching none
- **WHEN** the session view lists them under Commands
- **THEN** the first and second carry the "Reported by agent" label, and the third carries none

### Requirement: Inferred launches in the UI

The session view SHALL list a process launchd started for a call's `open -a` or `launchctl submit` under that launcher, marked as an inferred launch. The host graph SHALL offer a logical tree, when the read carries links, that hangs each launched process under its launcher with a distinct edge and label, the strict tree remaining the default. An inferred launch SHALL never be drawn as parentage.

#### Scenario: A launched process hangs under its launcher

- **GIVEN** a forest where launchd started a process, with a child of its own, for an `open` exec, and the read links the two
- **WHEN** the links are applied
- **THEN** the launched process and its child are under the `open` in fork order, the caller's forest is unchanged, and a link whose ends are absent or that would hang a process under its own descendant is not applied

#### Scenario: A session lists a launch under the call that asked

- **GIVEN** a Claude Code session whose call ran `open -a TextEdit`, and TextEdit, a root carrying the session's markers, linked to that `open`
- **WHEN** the operator opens the session's view
- **THEN** TextEdit is listed under the call's `open` with an "inferred launch" badge, and the session shows one call, not two

#### Scenario: The host graph toggles a logical tree

- **GIVEN** a host graph whose read links a launched process to its `open`
- **WHEN** the operator turns on "Logical tree", then off
- **THEN** the launched process is drawn under the `open` with a dashed edge and an "inferred launch" label, then back where its parentage puts it
- **AND** a read without links offers no such toggle

### Requirement: Loaded launchd jobs

Process detail SHALL list each job a launchctl exec loaded: its label, what it runs, and on hover the plist it came from, and SHALL say when the agent cut a definition to its bounds.

#### Scenario: Process detail names the jobs a launchctl loaded

- **GIVEN** a `launchctl load` whose row carries three jobs: one with program arguments, one with a program and cut, one with only a label
- **WHEN** its process detail opens
- **THEN** each is listed as a loaded job by label, the first two with what they run and the cut one marked, and the third with no program

### Requirement: Process search lineage filters

The fleet search page SHALL offer Agent, Agent session, Story root, Descendant of, Argument and Since filters on processes, kept in the URL like the others. Since SHALL reach back an hour, a day, a week or 30 days from when the search first read a page, every page reading the same window.

#### Scenario: Every curl any Claude Code session ran this week is one search

- **GIVEN** the search page with Path `curl`, Agent Claude Code and Since Last week
- **WHEN** it searches
- **THEN** one request asks for `path=curl`, `agent=claude-code`, a `from` a week before the search ran and a `to` when it ran

#### Scenario: A session, story or ancestor chip narrows the search

- **GIVEN** the search page with Agent session, Story root, Descendant of and Argument set
- **WHEN** it searches
- **THEN** each is passed to the endpoint as it was entered

### Requirement: Services under their app

The session view and the host graph's logical tree SHALL list a process the read links to an app as a `responsible_process` under that app, marked as a service rather than as lineage or an inferred launch. Such a row SHALL never fold into an identical sibling.

#### Scenario: A service hangs under the app responsible for it

- **GIVEN** a session that opened TextEdit and an XPC service the read links to TextEdit as `responsible_process`
- **WHEN** the session view lists the processes
- **THEN** the service is listed under TextEdit, badged as a service, with a tooltip saying macOS records the app as responsible for it

### Requirement: Session processes view

The session view SHALL offer a Processes lens listing every process the session ran as one tree under the agent process that ran it, with nothing hidden or folded, and the number of processes it lists. A process launchd adopted after its creator exited SHALL stay under its creator and be marked as reparented. When the agent was not seen, the commands SHALL be listed as roots.

#### Scenario: Every process is listed under the agent that ran it

- **GIVEN** a session whose agent process ran a command that forked a subshell copy of its shell, which backgrounded a sleep
- **WHEN** the operator opens the session's Processes lens
- **THEN** the agent leads, badged as the agent, with the command's shell, the subshell's copy and the sleep beneath it
- **AND** the lens counts every process it lists, the agent included

#### Scenario: A reparented process stays under its creator

- **GIVEN** a backgrounded sleep that exec'd after its subshell exited, so launchd adopted it
- **WHEN** the session's processes are listed
- **THEN** the sleep is listed under the subshell that created it and badged as reparented, and its creators are not

### Requirement: Socket daemon names

The Activity view SHALL name the daemon beside a `connect` row whose socket path matches a well-known daemon's: Docker and its Mac runtimes, Podman, ssh-agent, 1Password's SSH agent, PostgreSQL, MySQL, Redis, and mDNSResponder. It SHALL name none for another path or another operation.

#### Scenario: A connect to a well-known socket names its daemon

- **GIVEN** a session's connect rows to launchd's ssh-agent socket and to an unknown socket, and a delete of `/var/run/docker.sock`
- **WHEN** the operator opens the Files list
- **THEN** the ssh-agent row names "ssh-agent", and neither the unknown socket nor the delete names a daemon

### Requirement: Host timeline view

The host page SHALL offer a timeline view beside the process graph, selected in the URL, listing the active window's exec, connection and DNS events newest first with their process and detail, filterable by type and text, paged on demand, with the total. With the alert-chain focus on, it SHALL scope to the chain the server resolves for the alerted process and state how far that scope reached, and with it off show the whole host.

#### Scenario: Timeline view lists window events filterable by type

- **GIVEN** a host with exec, network, and DNS events in the active window
- **WHEN** the operator switches to the timeline view
- **THEN** the events are listed newest-first with their type and originating process
- **AND** selecting an event-type filter narrows the list to that type

#### Scenario: Timeline scopes to the alert chain

- **GIVEN** the host page entered for an alert with the alert-chain focus active
- **WHEN** the operator switches to the timeline view
- **THEN** the timeline asks the server for the alerted process's chain, lists only its events and indicates it is scoped to the chain
- **AND** turning the shared focus off widens the timeline to the full host event stream

#### Scenario: Timeline says so when it cannot scope to the chain

- **GIVEN** the host page entered for an alert whose chain processes carry no process generation
- **WHEN** the operator switches to the timeline view
- **THEN** the timeline lists the full host event stream
- **AND** it states that it is showing the whole host because the chain cannot be narrowed
- **AND** it does not simultaneously claim to be scoped to the alert chain

#### Scenario: Timeline distinguishes an absent chain from a chain without generations

- **GIVEN** the host page entered for an alert whose alerted process is no longer stored
- **WHEN** the operator switches to the timeline view
- **THEN** the timeline lists the full host event stream
- **AND** it states that the process is no longer stored
- **AND** it does not attribute the fallback to missing generation data

#### Scenario: Timeline admits an alert chain it could only partly scope

- **GIVEN** the host page entered for an alert whose chain carries a process generation on some of its processes but not all, or has more processes than the timeline can scope to
- **WHEN** the operator switches to the timeline view
- **THEN** the timeline scopes to the processes it can reach
- **AND** it states that only part of the chain was reached, and why
- **AND** it does not present itself as scoped to the whole alert chain

#### Scenario: The graph and timeline share one time window

- **GIVEN** the host page with a time window set on the graph view
- **WHEN** the operator switches to the timeline view
- **THEN** the timeline queries the same window
- **AND** switching back to the graph leaves the window unchanged

#### Scenario: A text filter narrows the timeline

- **GIVEN** the timeline view is displayed
- **WHEN** the operator enters a text filter
- **THEN** only events whose payload matches the text are listed

### Requirement: Tool command quoting

The session view SHALL read a tool call's command from its wrapper shell as the shell reads the eval's word: single-quoted runs, double-quoted runs with the escapes POSIX applies inside double quotes, and backslash escapes, joined, so that a command containing an escaped single quote is shown and paired with its reported tool call as the agent ran it.

#### Scenario: A command with the double-quoted escape reads as the agent ran it

- **GIVEN** a wrapper whose eval argument is `'open -b com.apple.TextEdit && sleep 5 && osascript -e '"'"'quit app "TextEdit"'"'"''`
- **WHEN** the session view reads its command
- **THEN** it reads `open -b com.apple.TextEdit && sleep 5 && osascript -e 'quit app "TextEdit"'`, and the escape at the start, middle or end of a command reads the same way

### Requirement: Agent prompt search

The Agent sessions page SHALL offer an operator holding `agent_prompt.read` a search of the prompts typed across every agent session, over the last day, week or 30 days, listing each prompt newest first with how long ago it was typed, its host, its session and the text around its match marked, a page at a time in the window first searched, each linking to its session opened on its Timeline grouped by prompt. It SHALL not be offered without `agent_prompt.read`.

#### Scenario: An operator finds a prompt across sessions

- **GIVEN** a session one of whose prompts holds a word no other prompt does
- **WHEN** an operator searches for that word in another case
- **THEN** the prompt alone is listed with its host and the word marked
- **AND** its link opens the session on its Timeline grouped by prompt, showing the prompt

#### Scenario: Only an operator who may read prompts can search them

- **GIVEN** an operator holding process read but not `agent_prompt.read`
- **WHEN** they open the Agent sessions page
- **THEN** no prompt search is offered, and one is once they hold `agent_prompt.read`

#### Scenario: Each prompt says when it was typed and which session it is in

- **GIVEN** a search that finds two prompts from one session and one from another
- **WHEN** the results are listed
- **THEN** each prompt's time reads as an age ("6m ago"), with the exact time on hover
- **AND** each names its session by the first 8 characters of its id, as the sessions list does, with the full id on hover and a link to the session, so the two prompts from one session show the same id

### Requirement: Agent session conversation view

The agent session view's Timeline, grouped by prompt, SHALL list the session's turns, each a row headed by its prompt, labelled as a prompt and as reported by the agent, that opens to the commands and tool calls made for it in the order they happened; what belongs to no prompt comes last. A turn with an alert, and every turn a search lists, SHALL open on its own. It SHALL say when a prompt was not captured or is hidden, load turns a page at a time, and send its search to the server.

#### Scenario: Each prompt shows what the agent did for it

- **GIVEN** a session whose prompts led to commands and file tool calls
- **WHEN** the operator opens the Timeline grouped by prompt
- **THEN** each prompt is listed closed, labelled "Prompt", with how many tool calls and processes it led to, and what belongs to no prompt is listed last under "Outside any prompt"
- **AND** opening a prompt lists its commands and tool calls in the order they happened, each tool call labelled as reported by the agent

#### Scenario: A prompt the operator may not read is shown as hidden

- **GIVEN** an operator without `agent_prompt.read`
- **WHEN** they open the Timeline grouped by prompt
- **THEN** each prompt reads "Prompt hidden", and a turn whose prompt was not captured reads "Prompt not captured"

### Requirement: Agent session header usage

The agent session header SHALL say what the session's messages used, from its totals: the models, the tokens with cache reads apart, and each permission mode the agent ran in with how many replies and over how long. Bypass permissions SHALL be flagged. A session that recorded no message's usage SHALL show no usage line. A session whose transcript starts well before its first process SHALL say when each began.

#### Scenario: The header says what the session's messages used

- **GIVEN** a session whose messages ran on one model, partly in bypass permissions mode
- **WHEN** the operator opens it
- **THEN** the header names the model, its tokens, and each mode with its replies and span, bypass permissions flagged

#### Scenario: Cache reads are shown apart from the tokens

- **GIVEN** a session whose messages read 48,000 tokens from the prompt cache and used 2,040 others
- **WHEN** the operator opens it
- **THEN** the header's total reads 2k tokens, split into input, cache write and output
- **AND** the 48k cache reads are named on their own as the context re-read on each reply, not counted in the total

#### Scenario: A transcript older than the agent says when recording began

- **GIVEN** a session whose transcript records messages eleven days before its first recorded process, as when the agent was installed while the session was running
- **WHEN** the operator opens it
- **THEN** the header says activity was recorded since its first process and prompts and usage since its transcript's first message
- **AND** a session whose first prompt came a few minutes before its first process says nothing of the kind

### Requirement: The session view searches its processes and activity on the server

The agent session view SHALL send a search in Processes to the server and list each process it found alone, with the rest on request, rather than searching only the pages it has loaded. In Activity it SHALL read each class's rows for the search from the server, keeping the session's totals.

#### Scenario: A Processes search finds a process not yet loaded

- **GIVEN** a session whose matching process lies past the tree pages loaded
- **WHEN** the operator searches in Processes
- **THEN** the view lists that process from the server's search, with more on request

#### Scenario: An Activity search reads the class from the server

- **GIVEN** a session's Activity
- **WHEN** the operator searches
- **THEN** each class lists the rows the server's search for it returns

### Requirement: Agent session summary tab

The agent session view SHALL list a Summary first among its views and open on it, built only on the session summary. It SHALL show the session as the card it is shared as: the tool calls its log reports beside the processes that ran, the files it changed, the domains it contacted, the programs it ran most and where it talked to. Alerts SHALL be a count with a link, and the Summary SHALL say how many of Claude Code's own files it left out.

#### Scenario: The summary is the first view

- **GIVEN** an agent session
- **WHEN** the operator opens it
- **THEN** it opens on its Summary, listed first among its views, which shows the session from its summary
- **AND** a session reached from another session's lineage opens on its Summary too, whichever view was open

#### Scenario: The summary describes the session

- **GIVEN** a session that made tool calls, ran processes, changed files in and outside its project, made temporary files, wrote Claude Code's own files, and talked to a Git host
- **WHEN** the operator opens its Summary
- **THEN** its card counts the tool calls beside the processes, the files changed with those outside the project and the temporary ones left out, and the domains, and groups the Git host by organization
- **AND** the alerts are a count with a link, and the Summary says how many of Claude Code's own files were left out

#### Scenario: An empty session reads as empty

- **GIVEN** a session that recorded no tool calls, processes, files, network activity or usage
- **WHEN** the operator opens its Summary
- **THEN** its card counts zero of each and lists no programs or destinations, and the Summary says no alert was raised

### Requirement: Agent session timeline view

The agent session view SHALL list what the session ran in one Timeline view, with a "Group by prompt" switch: on, it lists each prompt with the commands and tool calls made for it; off, it lists the commands alone in the order they started. It SHALL open grouped when the session recorded a prompt and ungrouped when it recorded none, keep the operator's choice in the browser across sessions, and open a link naming `conversation`, `commands` or `group=prompt` as it names, whatever was chosen.

#### Scenario: A session with prompts opens grouped by them

- **GIVEN** a session that recorded prompts
- **WHEN** the operator opens its Timeline
- **THEN** "Group by prompt" is on and each prompt is listed with what the agent did for it
- **AND** turning it off lists the session's commands alone

#### Scenario: A session with no prompt opens on its commands

- **GIVEN** a session that recorded no prompt
- **WHEN** the operator opens its Timeline
- **THEN** "Group by prompt" is off and the session's commands are listed

#### Scenario: A link to a replaced view opens the Timeline

- **GIVEN** a link to a session naming `view=conversation`
- **WHEN** the operator follows it
- **THEN** the session opens on its Timeline, grouped by prompt

#### Scenario: A prompt search result opens the Timeline grouped

- **GIVEN** an operator who turned "Group by prompt" off
- **WHEN** they follow a prompt search result to its session
- **THEN** the session opens on its Timeline grouped by prompt, searched for what found the prompt

### Requirement: Stable session view header

The agent session view SHALL lay out its header the same in the Timeline, Processes and Activity views, so the view switcher keeps its place: a header control one view does not use SHALL be hidden there while keeping its space, not removed.

#### Scenario: The Timeline's switches are hidden, not removed, outside it

- **GIVEN** a session view showing its Timeline, with the "Group by prompt" and "Show shell plumbing" switches
- **WHEN** the operator switches to Processes
- **THEN** both switches are hidden but keep their place in the header, and cannot be focused

### Requirement: Timeline headers stay selectable

A Timeline turn or command SHALL open and close from a click anywhere on its header and from its own toggle button, and SHALL keep its header's text selectable: a click that selects text, or the second click of a double-click, SHALL leave it as it was. A prompt the operator may read, and a command, SHALL offer a button copying its text.

#### Scenario: Selecting a prompt does not close it

- **GIVEN** an open turn in the Timeline
- **WHEN** the operator drags across its prompt to select it, or double-clicks a word of it
- **THEN** the text is selected and the turn stays open
- **AND** its copy button copies the whole prompt without opening or closing it

### Requirement: Agent session view pages its commands

The session view's Timeline, ungrouped, SHALL list the commands the server groups for the session a page at a time, offering the next page on request with how many remain. A search there SHALL ask the server for the commands it finds once the operator stops typing. The header SHALL count the session's commands and processes from its totals. Each read's cut SHALL be told with the view it cuts.

#### Scenario: The rest of the commands come on request

- **GIVEN** a session with more commands than one page
- **WHEN** its view opens
- **THEN** it lists the first page and offers the rest, saying how many
- **AND** asking for them lists the next page after the first, and no more is offered once none remain

#### Scenario: A search asks the server

- **GIVEN** a session's commands listed
- **WHEN** the operator types a search and stops
- **THEN** the view asks the server for the commands the search finds and lists only those

#### Scenario: The header counts the whole session

- **GIVEN** a session whose totals count more commands and processes than any page lists
- **WHEN** its view opens
- **THEN** the header counts the commands and processes its totals give

### Requirement: Agent session view pages its processes and activity

The session view's Processes SHALL offer the session's next processes on request, listing each under the process that created it when an earlier page read it. Each Activity class SHALL offer its next rows on request until none remain. A read that fails SHALL say so and SHALL offer the page again.

#### Scenario: The rest of the processes come on request

- **GIVEN** a session with more processes than its tree's first page
- **WHEN** the operator asks for the next processes
- **THEN** they are listed, each under its creator when an earlier page read it, and none is offered once the last page is read

#### Scenario: The rest of an activity list comes on request

- **GIVEN** a session whose DNS names outnumber the rollup's list
- **WHEN** the operator asks for the next rows, page by page
- **THEN** each page's rows are listed after the ones before, until the last, after which none is offered and the cut notice is gone

### Requirement: Agent sessions list

The UI SHALL offer an Agent sessions page listing AI agent sessions most recently active first, showing per session the agent and its version, the project directory, the host, how long ago it was last active, how long it ran, and its process and alert counts. A process count the server capped SHALL read as the count followed by `+`. Each time SHALL stay on one line, with the exact times on hover. The server SHALL page the list. A session SHALL open its session view.

#### Scenario: Sessions are listed with their project and activity

- **GIVEN** the server reports a Claude Code session on a host, working in `/private/tmp`, with 16 processes and 1 alert, last active 3 days ago after running for 2 hours 14 minutes
- **WHEN** the operator opens the Agent sessions page
- **THEN** the row shows the agent and version, `/private/tmp`, the host's name, `3d ago`, `2h 14m`, 16 and 1
- **AND** hovering the times shows when the session was last active, and when it started and was last active

#### Scenario: A capped process count says there are more

- **GIVEN** the server reports one session's process count as 10,000 and capped, and another's as 9,999
- **WHEN** the operator opens the Agent sessions page
- **THEN** the first reads `10,000+`, and hovering it says there are more than 10,000 processes
- **AND** the second reads `9,999` with nothing on hover

#### Scenario: The server pages the list

- **GIVEN** more sessions than one page holds
- **WHEN** the operator asks for more
- **THEN** the next page is requested with the server's cursor and appended to the rows already shown

#### Scenario: A session opens its activity

- **GIVEN** a listed session
- **WHEN** the operator activates it
- **THEN** that session's view opens

### Requirement: A command that read a credential says so

In the agent session view, a command whose process raised an `agent_credential_read` alert SHALL say beside it, whether open or closed, what the agent did with which credential, in the alert's words: "Tried to read your AWS credentials", or "Stopped from reading" one the guard refused, each linking to its alert and crediting its rule's author. The verdict SHALL be the one the rule wrote, whatever the opener's path says.

#### Scenario: A command names the credential it read

- **GIVEN** a session command with one alert for reading AWS credentials and one for a refused read of an SSH private key
- **WHEN** an operator opens the session
- **THEN** the command says "Tried to read your AWS credentials" and "Stopped from reading your SSH private key", each linking to its alert, and still does once the command is closed

### Requirement: The credential guard is edited in detection tuning

The Detection tuning page SHALL include an AI agent credential guard section showing the mode, each protected credential in plain words with its path, coverage and allowed tools, which are built in, and the last save. An operator with `detection_config.write` SHALL edit a draft of the whole policy and save it with a reason through `PUT /api/v1/detection-config/credential-guard`, naming the version the draft started from.

#### Scenario: The console shows the policy in plain words

- **GIVEN** a stored policy in detect mode over the built-in SSH key prefix and GitHub CLI token
- **WHEN** an operator opens Detection tuning
- **THEN** the section shows detect mode, each credential by name with its path in each home, what it covers and the tools allowed to read it, both marked built in, and who saved it last

#### Scenario: A credential being edited is not dropped

- **GIVEN** an operator editing a credential, which takes it out of the list into the form
- **WHEN** they clear the form's fields
- **THEN** saving the policy stays unavailable until the entry is saved back or the edit is cancelled, which puts it back where it was

#### Scenario: A changed policy is saved with a reason and pushed

- **GIVEN** an operator with `detection_config.write`
- **WHEN** they switch to protect, add AWS credentials allowed to one team, edit the GitHub CLI token's tools, and save with a reason
- **THEN** the whole policy is sent with the reason and the version the draft started from, and the section reports the saved version and the push

### Requirement: Data collection settings show and change prompt capture

Admin settings SHALL include a Data collection section, under `detection_config.read`, that says plainly whether agents capture the prompts people type to AI coding agents and what that means, and who last changed it. An operator with `detection_config.write` SHALL be able to switch capture on or off; the change SHALL require a reason, SHALL name the version it started from, and SHALL report how far its push reached.

#### Scenario: The page says plainly that prompts are captured

- **GIVEN** agent settings with prompt capture on
- **WHEN** an operator opens Data collection settings
- **THEN** the switch is on and the page says agents send the prompts people type to AI coding agents
- **AND** it says that `EDR_CAPTURE_PROMPTS=0` on a Mac keeps them there whatever the setting

#### Scenario: Turning capture off asks for a reason and reports the push

- **GIVEN** an operator permitted `detection_config.write`
- **WHEN** they switch capture off and give a reason
- **THEN** the change is sent with the reason and the version the page loaded
- **AND** the page shows the new state and how many enrolled hosts the change was queued for
- **AND** when someone else changed the settings first, the page says so and offers to load the latest

### Requirement: An agent session says when its file activity is incomplete

A session's Summary and the card it is shared as SHALL say how many file operations were not recorded when its digest counts any, and SHALL say nothing of it otherwise.

#### Scenario: The Summary says how many file operations were not recorded

- **GIVEN** a session whose digest counts 309 unrecorded file operations
- **WHEN** its Summary is shown
- **THEN** it says 309 file operations were not recorded, so its file counts leave them out
- **AND** the card notes "309 operations not recorded" under its files changed

### Requirement: Folded agent file rows name their process count

The Files tab and the host timeline SHALL say how many processes an agent file row folds, when it folds several.

#### Scenario: A fan-out's row names how many processes it counts

- **GIVEN** a file row folded from 80 processes under `xargs`
- **WHEN** the Files tab or the host timeline shows it
- **THEN** the Files tab names "up to 80 processes under" the process, since its count sums each second's fold, and the timeline spells the operation "by 80 processes"

### Requirement: A laptop install has personal defaults

On a server whose profile is `laptop`, the console SHALL open on Agent sessions for an operator who can read them, and Admin settings SHALL offer single sign-on, containment and service accounts only once the person turns on **Show advanced settings**, a choice the browser keeps. Every page SHALL stay reachable by its address. A `server` profile SHALL keep the alert queue first and offer every section with no switch.

#### Scenario: A laptop opens on Agent sessions

- **GIVEN** an operator who can read alerts and agent sessions
- **WHEN** they open the console's root on a laptop, and on a server
- **THEN** the laptop shows Agent sessions and the server the alert list

#### Scenario: Fleet settings are behind a switch

- **GIVEN** an operator who can open every Admin settings section, on a laptop
- **WHEN** they open Admin settings, then turn on **Show advanced settings**
- **THEN** single sign-on, containment and service accounts are offered only after the switch is on, and the browser keeps the choice

### Requirement: The first-run checklist walks the approvals from live health

The console SHALL offer a first-run checklist that lists, in order, the approvals a Mac needs to capture: the security extension, the network extension, network filtering, Full Disk Access for the security extension and for the agent, the first event, and the first agent session. Each step SHALL show whether it is done, needs the person, or is waiting, and where to make it, read from the Mac's live agent health. A refused Full Disk Access grant SHALL show as a step that needs the person.

#### Scenario: Each approval shows where it stands

- **GIVEN** a Mac whose agent reports some approvals made and others not
- **WHEN** the person opens the checklist
- **THEN** the steps are listed in order, the made ones done, and each open one says where to make it

#### Scenario: A refused Full Disk Access grant is a red step

- **GIVEN** a Mac whose security extension or agent reports `full_disk_access_missing`
- **WHEN** the person opens the checklist
- **THEN** that component's Full Disk Access step is shown red as needing the person, with where to grant it

#### Scenario: The checklist follows the Mac as it is set up

- **GIVEN** an open checklist with a step left
- **WHEN** the agent next reports the approval made
- **THEN** the step turns done without a reload, and once every step is done the checklist stops rereading and points to Agent sessions

### Requirement: The service accounts page shows when each credential expires

The service accounts page SHALL show each account's expiry as a date with the time remaining, and SHALL flag an active account expiring within 14 days. The one-time secret card SHALL state the expiry of the credential just issued. The page SHALL offer Rotate only on an active account.

#### Scenario: The list shows expiry and flags a near one

- **GIVEN** an active service account expiring in 5 days
- **WHEN** an operator opens the service accounts page
- **THEN** the account's row shows its expiry date and the time remaining
- **AND** the row is flagged as expiring soon

#### Scenario: The secret card states the expiry

- **GIVEN** an operator who creates or rotates a service account
- **WHEN** the one-time secret card appears
- **THEN** it states when the credential expires

#### Scenario: A dead account offers no rotate

- **GIVEN** a revoked or an expired service account
- **WHEN** an operator views its row
- **THEN** the row offers no Rotate action

### Requirement: Session view reads a large command whole

When a command's processes are listed in part, the session view SHALL say so and offer "Show all N processes", which reads the command whole and lists it in place; a failed read SHALL say so and leave the offer to retry.

#### Scenario: A command listed in part is read whole on request

- **GIVEN** a command of 26 processes of which the page lists 6
- **WHEN** the operator chooses "Show all 26 processes"
- **THEN** the command is read whole and its processes are listed, the first 20 and the rest on request

#### Scenario: A failed read of a whole command says so

- **GIVEN** a command listed in part whose whole read fails
- **WHEN** the operator chooses "Show all N processes"
- **THEN** the view says the processes could not be loaded, keeps what it listed, and offers the read again

### Requirement: A shared session image carries no identifying detail

A session shared as an image SHALL be drawn only from a card of counts, program names without arguments and domains, every string on which has usernames, hostnames, IP addresses and user@host pairs removed and home folders shown as `~`. An address SHALL never appear as a domain, and the card SHALL never carry a title, the project's name or an internal domain.

#### Scenario: What names a person or a machine is removed

- **GIVEN** text holding a home folder, a user@host pair, IPv4 and IPv6 addresses, an internal hostname, and the session's own username and hostname
- **WHEN** it is redacted
- **THEN** the home folder reads `~` and each of the others is removed, while a longer word containing the username is left alone

#### Scenario: The card shows no title, project or internal domain

- **GIVEN** a session in a project, with programs run by full path, public, internal and address domains, and a read the credential guard stopped
- **WHEN** its card is built
- **THEN** it shows no title and no project, programs by name only, public domains only and counts only them, and the stopped read in the sharer's words

#### Scenario: No username, hostname or address survives

- **GIVEN** any session whose agent name, project, programs and domains carry its username, hostname and IP addresses
- **WHEN** its card, caption and alt text are built
- **THEN** none of them contains the username, the hostname, its first label or any of the addresses

### Requirement: A session can be shared as an image made in the browser

The Summary SHALL show the session's card as the 1080 x 1350 image it shares, and offer to share it as a PNG drawn at twice that size, made in the browser from the redacted card with no request. It SHALL copy the image or download it, copy a suggested caption, share on LinkedIn or X, and use the system share sheet where the browser has one, and SHALL neither draw the card nor offer any of them while the host's name is unread or empty.

#### Scenario: The Summary shows the image it shares

- **GIVEN** a session's Summary
- **WHEN** the person copies its image
- **THEN** the PNG is drawn from the SVG the Summary shows, so what is shared is what was seen

#### Scenario: The image is drawn in the browser without a request

- **GIVEN** a card
- **WHEN** it is exported
- **THEN** its SVG is drawn from a data URL onto a canvas twice the card's size and saved as a PNG, and no network request is made

#### Scenario: The image is copied or downloaded, and the caption copied

- **GIVEN** a session's Summary with its card drawn
- **WHEN** the person copies the image, downloads it, or copies the caption
- **THEN** the clipboard receives an `image/png` item, a PNG file is saved, or the clipboard receives the caption, and the Summary says which

#### Scenario: A site's composer opens with the image copied to paste

- **GIVEN** a session's Summary with its card drawn
- **WHEN** the person presses Share on LinkedIn or Share on X
- **THEN** the site's composer opens in a new tab with the caption filled in, and the image is copied for the person to paste, since neither site takes an image in a link

#### Scenario: The system share sheet takes the image where the browser has one

- **GIVEN** a browser whose share sheet can share a PNG file
- **WHEN** the person shares through it
- **THEN** the sheet receives the PNG and the caption, closing it is not reported as a failure, and a browser that cannot share the file is not offered the sheet

#### Scenario: A host whose name cannot be read is not shared

- **GIVEN** a host whose name the Summary cannot read
- **WHEN** the person opens a session's Summary
- **THEN** it says the card cannot be checked for the name, shows no card, and offers nothing to copy, download or post

### Requirement: Sessions list bypass badge

The Agent sessions page SHALL badge the row of each session that ran with permissions bypassed "Bypass permissions", the badge's title saying a fork of a bypassed session carries it too.

#### Scenario: A bypassed session's row is badged

- **GIVEN** two sessions on a host, one whose messages were written with permissions bypassed
- **WHEN** the operator opens the Agent sessions page
- **THEN** only the bypassed session's row is badged

### Requirement: Sessions list tokens

The Agent sessions page SHALL list each session's input, cache-write and output tokens compactly, with the exact count in the cell's title, its cache reads named apart there, and leave the cell empty when the server gives none.

#### Scenario: A session lists its tokens

- **GIVEN** a session that used 1,234,567 tokens
- **WHEN** the operator opens the Agent sessions page
- **THEN** its Tokens cell reads 1.2M, and its title gives the exact count

#### Scenario: Cache reads are named apart on hover

- **GIVEN** a session that used 2,000,000 tokens and read 1,212,000,000 more from the prompt cache
- **WHEN** the operator opens the Agent sessions page
- **THEN** its Tokens cell reads 2M, and its title gives the 2,000,000 tokens plus the 1,212,000,000 cache reads, named as the context re-read on each reply

### Requirement: Data collection settings show the store size

The Data collection page SHALL show how much disk the event archive and the database take, their total, and how long events are kept, and SHALL warn, naming what to change, when the server flags the total as past its threshold. A failed read SHALL be reported in that section alone.

#### Scenario: The page shows the store size and retention

- **GIVEN** stores taking 80 GB of events and 30 GB of other data, with events kept 7 days
- **WHEN** an operator opens Data collection
- **THEN** the page says the stores take 110.0 GB, split as 80.0 GB in the event archive and 30.0 GB in the database, and that events are kept for 7 days

#### Scenario: The page warns past the threshold

- **GIVEN** a report the server flags as past its 100 GB threshold
- **WHEN** an operator opens Data collection
- **THEN** the page warns that the stores are past 100.0 GB and names `EDR_EVENT_RETENTION_DAYS`

### Requirement: Tuning table figures are static and a rule names its page

The detection tuning table SHALL show each Observed and Cost figure as plain text that does nothing when clicked, focused or hovered, and the Cost cell SHALL include the worst single evaluation beside the total and the mean. The Rule cell SHALL link to that rule's detail page.

#### Scenario: No figure moves the table

- **GIVEN** the detection tuning table with Observed and Cost figures
- **WHEN** an operator clicks, taps or focuses a figure
- **THEN** nothing is revealed and no column changes width

#### Scenario: The Cost cell carries the worst case

- **GIVEN** a rule with evaluation statistics
- **WHEN** an operator opens the detection tuning view
- **THEN** the rule's Cost cell shows the total, the mean and the worst single evaluation

#### Scenario: The rule opens its detail page

- **GIVEN** a rule in the detection tuning table
- **WHEN** an operator selects the rule's name
- **THEN** the rule's detail page opens

### Requirement: Unsaved work survives a reauthentication

When a save needs a fresh sign-in through the identity provider, which leaves the page, the console SHALL keep the page's unsaved work, say so, and put it back on return with a notice. It SHALL NOT save or re-run the action for the operator, who reviews the restored work and saves again. Work that cannot be kept SHALL be said to be lost before the page is left.

#### Scenario: Unsaved work is kept across the sign-in

- **GIVEN** a page with unsaved work and a save that needs a fresh sign-in through the identity provider
- **WHEN** the operator continues to the identity provider
- **THEN** the work is saved in the browser before the page is left
- **AND** the dialog said that the work would be kept and that signing in saves nothing

#### Scenario: Unsaved work is restored and not saved for the operator

- **GIVEN** unsaved work kept across a sign-in
- **WHEN** the operator returns to the page
- **THEN** the work is put back and a notice says it was kept
- **AND** nothing has been saved, and the save is not run again
- **AND** a restored edit of a shared setting is saved against the version it was edited against, so a change made meanwhile by someone else is refused rather than overwritten

#### Scenario: Saved work is not restored when it is stale or from another page

- **GIVEN** saved work older than 15 minutes, saved for another page or another rule, written by a different operator, or not of the page's own shape
- **WHEN** a page is opened
- **THEN** that work is not restored into it

#### Scenario: Work that cannot be kept is said to be lost

- **GIVEN** a page with unsaved work and a browser that refuses to store it
- **WHEN** the operator continues to the identity provider
- **THEN** the dialog says the work will be lost and does not leave until the operator continues again

#### Scenario: A dialog with saved work is reopened by its page

- **GIVEN** unsaved work in a dialog, such as adding or editing an application control rule, kept across a sign-in
- **WHEN** the operator returns to the page
- **THEN** the page reopens that dialog, and only that dialog
- **AND** the work is put back as it opens, with a notice, and a later close and reopen starts empty as it always did

#### Scenario: A restored edit keeps what someone else changed meanwhile

- **GIVEN** an edit of an existing item kept across a sign-in, in which the operator changed some fields and left others alone
- **WHEN** someone else changes a field the operator left alone before the operator returns
- **THEN** the restored edit contains the operator's changes and the item's current value for the field they left alone
- **AND** saving it does not write the old value back

### Requirement: Activity lists show as they arrive

The Activity tabs SHALL read the scope's totals and each class's first page at once and SHALL show each as it arrives, a class's count once the totals are in. Until the operator picks a class, the first class whose list arrived with rows SHALL be shown, and while none has, the first to arrive.

#### Scenario: A list shows before the totals and the other lists

- **GIVEN** a scope whose totals and Files and Network lists are still being read
- **WHEN** its DNS list arrives
- **THEN** the DNS list is shown, its totals line says it is counting, and the other classes say they are loading

### Requirement: A DNS row lists every process that resolved its name

The DNS list SHALL list each name once, naming in its process cell every process that resolved it that the server lists, each selectable as a single process is, and how many others resolved it beyond those.

#### Scenario: A name several processes resolved lists each of them

- **GIVEN** a name eighteen processes resolved, of which the server lists two
- **WHEN** the DNS tab lists it
- **THEN** it is one row whose process cell names both and says sixteen others resolved it
- **AND** selecting one selects that process at its own first lookup of the name

### Requirement: Activity times read as an age

The Files, Network and DNS lists SHALL show when each row was first and last seen as an age relative to now, such as "6m ago", the way the Agent sessions list shows a time, with the exact time as each one's tooltip. A row seen once SHALL show no last.

#### Scenario: First and Last read as an age with the exact time on hover

- **GIVEN** a DNS name first resolved six minutes ago and a connection made once
- **WHEN** the operator opens the scope's activity
- **THEN** the DNS row's First reads "6m ago" with its exact time as the tooltip
- **AND** the connection's Last is empty

### Requirement: The DNS list sorts by name

The DNS list's Name header SHALL order the rows listed by name when selected, and back to when each was first seen when selected again, and SHALL state the order it applies. The order SHALL hold while the operator visits another class and returns.

#### Scenario: The Name header sorts the DNS list

- **GIVEN** a DNS list whose names were first resolved out of alphabetical order
- **WHEN** the operator selects the Name header
- **THEN** the rows are listed by name and the header states it sorts ascending
- **AND** selecting it again lists them by when each was first seen

### Requirement: Activity cells keep one line and cut paths in the middle

Each cell of an activity table (Files, Network, DNS) SHALL keep its value on one line, except a DNS row's answers and resolving processes, which SHALL wrap within a capped width. The path column SHALL take the width the other columns leave, each path cut in its middle to keep its start and last two segments in view, or cut at their start when they alone overflow, with the whole path as its tooltip. A table wider than its frame SHALL scroll sideways.

#### Scenario: A file path in the process detail panel reads whole

- **GIVEN** a process whose file activity names a path longer than the panel's path column would otherwise allow
- **WHEN** the operator opens its Files activity in the process detail panel at an 800 pixel wide viewport
- **THEN** the path's cell is one line tall

#### Scenario: A long path is cut in its middle and shown whole on hover

- **GIVEN** a file row whose path is longer than its cell, a rename between two such paths, and a connect to a well-known daemon's socket
- **WHEN** the Files tab lists them
- **THEN** each cell holds its paths, the rename's arrow and the daemon's tag in one row, each path showing its start and its parent directory and name with the cut between them, and carrying its whole path as its tooltip
- **AND** a copy of the cell keeps the whole paths with a space between its parts

#### Scenario: A name too long for its cell keeps the path's start

- **GIVEN** a file row whose folder and file name alone are wider than its cell, such as a long name under `/tmp`
- **WHEN** the Files tab lists it in a narrow panel
- **THEN** the path's start (`/tmp`) stays in view and the name is cut at its start, the cut marked with an ellipsis

#### Scenario: The path column takes the free width

- **GIVEN** a session's Files tab on a 1920 pixel wide window, listing a path wider than its table
- **WHEN** it is shown
- **THEN** the path fills the width the other columns leave, and the table does not scroll sideways

#### Scenario: A long answer list wraps within its cap

- **GIVEN** a DNS name answered by more addresses than fit the answers cap on one line
- **WHEN** the DNS tab lists it
- **THEN** its answers wrap onto further lines within the cap, and the table does not widen past it

### Requirement: A laptop opens its setup checklist after the first admin is set up

On a server whose profile is `laptop`, the console SHALL open the first-run checklist right after the first admin's passkey is registered, for an operator who can read hosts. Any later visit to the console's root SHALL open Agent sessions as before, and a `server` profile SHALL keep the alert queue first after setup too. The checklist SHALL name the email a break-glass operator signs in with.

#### Scenario: The first sign-in lands on the checklist

- **GIVEN** a laptop install whose first admin has just registered their passkey
- **WHEN** the setup page hands them to the console
- **THEN** the console shows **Set up this Mac**, and a later visit to the root shows Agent sessions

#### Scenario: The checklist names the email to sign in with

- **GIVEN** an operator signed in with the break-glass account, whose setup asked only for a password and a passkey
- **WHEN** they open **Set up this Mac**
- **THEN** it tells them to sign in again with that account's email, the password they set and their passkey, and an SSO operator sees no such line

### Requirement: The first-run checklist asks for a restart an upgrade left pending

When the Mac's agent reports that its network extension needs a restart to finish an upgrade, the checklist SHALL show network filtering as a step that needs the person, telling them to restart the Mac, instead of waiting for an approval macOS will not ask for until then.

#### Scenario: A pending restart is asked for

- **GIVEN** a Mac whose agent reports the network extension `reboot_required`
- **WHEN** the person opens the checklist
- **THEN** network filtering is shown red, saying to restart this Mac because an upgrade on some Macs needs a restart before network events resume, and it turns done once the extension reconnects after the restart and filtering is capturing

### Requirement: A laptop install signs in with the owner's passkey

On a laptop install, the login page SHALL offer one sign-in button, "Sign in with Touch ID", which signs the owner in with their passkey alone, and SHALL NOT show the single sign-on button or the break-glass link. The email, password and passkey form SHALL stay a click away, its email filled in. On a server install, the page SHALL show single sign-on and the break-glass link as before. The page SHALL show no sign-in control until it has read the profile.

#### Scenario: The laptop login page shows one passkey button

- **GIVEN** a laptop install and a browser with no session
- **WHEN** the owner opens the login page and clicks the one button, "Sign in with Touch ID"
- **THEN** the page shows no single sign-on button and no break-glass link
- **AND** the button runs the passkey-only ceremony for the email of the last sign-in in that browser, or with none for any passkey the browser holds for the site, and signs the owner in to the console with no email or password typed

#### Scenario: The email and password form is a click away

- **GIVEN** a laptop install's login page
- **WHEN** the owner chooses "Use your email and password", or a Touch ID sign-in fails
- **THEN** the email, password and passkey form is shown with the email filled in, `admin@rawtrail.local` when the browser remembers none, and a failure says why
- **AND** a sign-in through it is remembered as the email the next Touch ID sign-in uses

#### Scenario: The server login page is unchanged

- **GIVEN** a server install and a browser with no session
- **WHEN** the operator opens the login page
- **THEN** it shows the "Continue with single sign-on" button and the "Break-glass login" link, and no passkey form

### Requirement: The host detail shows the events the agent dropped

The host detail's health conditions SHALL show an agent's `event_capture` component as "Event capture", with its status and message, so an operator sees that a host lost telemetry and how much.

#### Scenario: Dropped events are shown with their count

- **GIVEN** a host whose agent reports `event_capture` as `degraded` because it dropped events
- **WHEN** the operator opens the host's health details
- **THEN** an "Event capture" condition shows the message with the number of events dropped, and the host's attention dot is amber

### Requirement: The Summary lists a session's alerts by rule

The session Summary SHALL list the session's alerts by rule from the server's counts, rarest first, each with its count, highest severity and span, opening to its latest alerts, each linking to the alert and to the command that raised it in the Timeline. The Alerts page SHALL take a host, session and rule scope from its link.

#### Scenario: A session's alerts are listed by rule

- **GIVEN** a session with 1,772 alerts of one rule and 2 critical alerts of another
- **WHEN** the operator opens its Summary
- **THEN** the rule with 2 alerts is listed first, with its count and a critical badge, without scrolling or loading more
- **AND** the other rule is listed after it with 1,772

#### Scenario: An alert opens the command that raised it

- **GIVEN** a rule's row in the Summary
- **WHEN** the operator opens it
- **THEN** its latest alerts are listed, each linking to its alert and to the Timeline opened on the command that started its process
- **AND** the Timeline opened that way lists that one command, wherever it is in the session, until the operator asks for every command
- **AND** a rule with more alerts than are listed links to all of them in the Alerts page

#### Scenario: The Alerts page takes a session scope from its link

- **GIVEN** a link to the Alerts page naming a host, a session, a rule and every status
- **WHEN** the operator follows it
- **THEN** the page lists only those alerts, says what it is scoped to, and offers every alert
