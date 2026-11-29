# Agent XPC Receiver Specification

## Purpose

The agent's XPC receivers are the device-side ingestion edge of the Go agent. They open and maintain Mach connections to the system extension and the network extension, surface inbound event bytes onto Go channels, and surface outbound policy pushes back to the system extension. Because the extensions broadcast events without any acknowledgement, the receiver is responsible for staying connected through extension restarts, transient XPC errors, and brief gaps between the two processes' lifetimes.

This capability defines how the agent maintains those connections, how it recovers when an extension is unavailable or restarts, and what observable guarantees and non-guarantees the rest of the agent (queue, uploader, commander) can rely on. It does not define the wire format of events; that contract is owned by the endpoint event collection capability.

## Requirements

### Requirement: Two parallel receiver loops

The agent SHALL run two independent receiver loops, one for the system extension's Mach service and one for the network extension's Mach service. The two loops MUST be independent: a failure on one MUST NOT stop event ingestion on the other.

#### Scenario: Network extension is down while system extension is up

- **GIVEN** the agent is running and connected to the system extension
- **WHEN** the network extension is not running
- **THEN** the agent continues receiving events from the system extension
- **AND** the agent continues attempting to connect to the network extension in the background

#### Scenario: System extension restarts while network extension stays up

- **GIVEN** the agent is connected to both extensions
- **WHEN** the system extension restarts
- **THEN** the agent reconnects to the system extension
- **AND** the agent's connection to the network extension is unaffected

### Requirement: Exponential reconnect backoff

When a receiver fails to establish a connection to an extension, the agent SHALL retry with exponential backoff starting at one second and capped at thirty seconds. Once a connection is successfully established, the backoff for that receiver MUST reset so the next disconnect retries quickly.

#### Scenario: Repeated connection failures back off

- **GIVEN** the agent has just started and the system extension is not yet listening
- **WHEN** the receiver fails to connect repeatedly
- **THEN** the gap between attempts grows from one second toward a thirty-second cap
- **AND** the agent does not busy-loop against the missing peer

#### Scenario: Backoff resets after a successful connection

- **GIVEN** the receiver has been backing off after several failed connection attempts
- **WHEN** the next attempt succeeds and a session begins
- **THEN** the backoff resets to its initial value
- **AND** if that session later disconnects the next reconnect attempt happens promptly

### Requirement: Auto-reconnect after extension restart

When an XPC connection is interrupted, invalidated, or terminated, the receiver SHALL tear down the dead connection and attempt to reconnect. The receiver MUST treat all of these XPC error conditions as triggers to reconnect.

#### Scenario: Extension is killed and respawned

- **GIVEN** the agent is connected to an extension and receiving events
- **WHEN** the extension process is killed and respawned by the operating system
- **THEN** the agent observes the connection error
- **AND** the agent reconnects to the extension once it is listening again
- **AND** event delivery resumes

### Requirement: Dropped events during disconnect are tolerated

The agent SHALL accept that any events emitted by an extension during the gap between disconnect and reconnect are not delivered to the agent. The agent MUST NOT crash, deadlock, or stop processing on the basis of missed events; it MUST continue with whatever events the extension delivers after reconnection.

#### Scenario: Events occur during a reconnect window

- **GIVEN** the agent is briefly disconnected from an extension
- **WHEN** the extension emits events while the agent is disconnected
- **THEN** the agent does not see those events
- **AND** when the agent reconnects it begins processing subsequent events normally

### Requirement: Outbound policy push routed to active connection

The agent SHALL provide a mechanism for sending policy updates to the system extension over the same XPC connection. A policy push MUST succeed only when an active connection to the system extension is available; if no connection is available the push MUST fail with an error so the caller can retry once the connection is re-established.

#### Scenario: Policy push during an active connection

- **GIVEN** the agent has an active XPC connection to the system extension
- **WHEN** the agent attempts to push a policy update
- **THEN** the push is delivered to the system extension over that connection
- **AND** the call returns success once the message has been handed to XPC

#### Scenario: Policy push while disconnected

- **GIVEN** the agent has no active connection to the system extension
- **WHEN** the agent attempts to push a policy update
- **THEN** the push fails with an error
- **AND** the caller is responsible for retrying once a connection is re-established

### Requirement: Events flow into the queue without blocking the receiver

The receiver SHALL deliver received events into a downstream channel without blocking on the channel. If the downstream buffer is full the receiver MAY drop the affected event but MUST surface the loss via a warning so operators can detect the condition, and MUST keep reading subsequent events from the XPC connection. To avoid flooding the log when a slow consumer sustains a backlog, the receiver SHALL rate-limit the warning per affected service: it MUST emit a warning on the first drop after a quiet period so the onset is visible promptly, then MAY suppress further warnings for that service within a bounded interval, folding the suppressed drops into the next emitted warning. Each emitted warning MUST identify the affected service and MUST carry the count of dropped events it accounts for, so an operator sees the magnitude of loss without one log line per dropped event. Each service's rate-limit window is independent.

#### Scenario: Downstream consumer falls behind

- **GIVEN** the receiver is delivering events into a buffered channel
- **WHEN** the consumer is too slow and the channel fills up
- **THEN** the receiver drops the event that could not be enqueued
- **AND** the receiver logs a warning identifying the affected service and the count of dropped events
- **AND** the receiver continues reading subsequent events

#### Scenario: Sustained drops are coalesced into a throttled summary

- **GIVEN** the receiver has already warned about a full channel for a service
- **WHEN** further events for that service are dropped within the rate-limit interval
- **THEN** the receiver does not emit a warning per dropped event
- **AND** once the interval elapses the next drop emits a single warning carrying the count of events dropped since the previous warning
- **AND** a drop on a different service emits its own warning independently of the first service's interval

### Requirement: Clean shutdown on context cancellation

When the agent's operating context is cancelled (for example, on SIGTERM), the receiver loops SHALL exit and close their XPC connections. No further reconnection attempts MUST be made after cancellation.

#### Scenario: Agent receives SIGTERM

- **GIVEN** the agent is running with both receiver loops active
- **WHEN** the agent process is sent SIGTERM
- **THEN** both receiver loops stop attempting to reconnect
- **AND** both receiver loops disconnect their XPC connections
- **AND** the agent shutdown proceeds without being blocked by the receivers

### Requirement: Distinct signal when a sysext upgrade leaves the NE registration stale

When the agent cannot establish the network-extension XPC connection while a previous network-extension version is pending removal on reboot and the new version is activated and enabled, the agent SHALL signal that a reboot is required, in its log and as the extension's health, once per stale episode until the next connection. Otherwise it SHALL keep the generic connect-failure warning.

#### Scenario: NE connect keeps failing while a prior version waits to uninstall on reboot

- **GIVEN** a system-extension upgrade has been staged and the previous network-extension version is waiting to uninstall on reboot
- **AND** the new network-extension version is activated and enabled
- **AND** the agent's network-extension receiver cannot establish its XPC connection
- **WHEN** the receiver has failed to connect past the grace threshold
- **THEN** the agent emits the distinct reboot-required signal, in its log and as the network extension's health, so an operator sees it in the console and not only in the agent log
- **AND** it does not repeat the signal on every subsequent failed attempt within the same episode

#### Scenario: A not-yet-approved network extension keeps the generic warning

- **GIVEN** no previous network-extension version is pending removal on reboot
- **AND** the agent's network-extension receiver cannot establish its XPC connection
- **WHEN** the receiver fails to connect
- **THEN** the agent emits the generic connect-failure warning and not the upgrade-reboot signal

#### Scenario: Awaiting approval is not a reboot

- **GIVEN** previous network-extension versions waiting to uninstall on reboot, as an upgrade leaves them until the next restart
- **AND** the new version is activated and waiting for the person to approve it
- **WHEN** the agent checks whether a reboot finishes the upgrade
- **THEN** it reports no reboot, so the receiver keeps the generic warning and the extension stays `never_connected`, since approving it is what connects the agent

#### Scenario: Switched off is not a reboot

- **GIVEN** a previous network-extension version waiting to uninstall on reboot
- **AND** the new version is activated but switched off
- **WHEN** the agent checks whether a reboot finishes the upgrade
- **THEN** it reports no reboot, since a restart does not switch the extension back on

### Requirement: A credential guard push before the connection is replayed

A credential guard policy that finds no extension connection SHALL fail its command and SHALL be held, newest by epoch then version, and sent once when a connection is published, as a watched-path set is. The two pushes SHALL be held apart, so neither displaces the other.

#### Scenario: A policy pushed before connecting is replayed

- **GIVEN** two policies pushed, newest first, and a watched-path set, all before the extension connects
- **WHEN** the extension connects
- **THEN** it is sent the newer policy and the set, once each
- **AND** a later connection is not sent them again

### Requirement: A watched-path push before the connection is replayed

The agent SHALL send the newest watched-path set that found no connection to the system extension as soon as a connection is published, newest by epoch and then version as the extension orders them, not by arrival. The push's command still fails, because it did not reach the extension when it was made. The set is not otherwise sent again for hours, and a freshly installed host is pushed it before its extension is approved.

#### Scenario: A push before the extension connects is replayed

- **GIVEN** the agent has no connection to the system extension
- **AND** it is asked to push the watched paths
- **WHEN** a connection to the extension is published
- **THEN** the agent sends the extension those watched paths
- **AND** the push's command was reported failed when it was made

#### Scenario: A later push replaces an earlier one

- **GIVEN** the agent has no connection and has been asked to push two watched-path sets in turn, the second the newer
- **WHEN** a connection is published
- **THEN** the agent sends only the newer set

#### Scenario: An older set arriving later does not replace it

- **GIVEN** the agent has no connection and is asked to push a newer set and then an older one, as a poll delivers them newest first
- **WHEN** a connection is published
- **THEN** the agent sends only the newer set

#### Scenario: A replayed push is sent once

- **GIVEN** a watched-path push was replayed on a connection
- **WHEN** the connection drops and another is published
- **THEN** the agent does not send that push again

### Requirement: A burst is written in batches

The agent SHALL write the events a receiver delivers to its queue in batches: one transaction for the events waiting together in the receiver's channel, up to a bound, written once the channel is empty. A batch SHALL be durable when its write returns and SHALL fail whole on a storage error. Network and DNS events keep the coalescer's own flush. What was gathered SHALL be written when the connection ends or the agent stops, before the queue closes.

#### Scenario: A burst of events is written in batches

- **GIVEN** a burst of process activity that leaves more events waiting in the receiver's channel than the bound
- **WHEN** the agent takes them
- **THEN** it writes them in batches of at most the bound, the last as soon as the channel is empty, each in one transaction and in the order delivered, while network and DNS events among them are buffered and merged by the coalescer and written at its flush, as before
- **AND** on edr-dev a storm of 288,000 events in 24 seconds was written with no event dropped, where per-event commits had dropped about 120,000 of 144,000 in 11 seconds

### Requirement: The reboot hint carries the host's extension state

When the agent logs that an upgrade left the network extension's registration stale, the log line SHALL carry what the host showed at that moment: each of the product's extension versions and its state, and the launchd jobs and Mach services naming them. It SHALL be gathered once per stale episode, with the hint.

#### Scenario: The reboot hint carries what the host showed

- **GIVEN** a network extension the agent cannot reach after an upgrade, with a previous version pending removal and the new one enabled
- **WHEN** the agent logs the reboot-required hint
- **THEN** the line carries each extension version with its state and the launchd lines naming the extensions, including whether `group.io.rawtrail.networkextension` is registered
- **AND** it is gathered once for the episode, not on every failed attempt
