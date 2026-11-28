## ADDED Requirements

### Requirement: Another enrollment's policy replaces the stored one

The security extension SHALL order a pushed application control snapshot, watched-path set or credential guard policy by epoch and version only against one stamped with the same enrollment. A document stamped with a later enrollment SHALL replace the stored one whatever its order, and one stamped with an earlier enrollment SHALL be refused whatever its order. An unstamped document SHALL never replace a stamped one, and two unstamped documents SHALL be ordered as before.

#### Scenario: The order holds within an enrollment

- **GIVEN** a stored document stamped with one enrollment
- **WHEN** a document with the same stamp arrives that is not ahead of it, or one with no stamp
- **THEN** it is turned away, and one that is ahead is accepted
- **AND** an application control snapshot naming another policy is accepted within the enrollment and refused from an earlier one

#### Scenario: A new server's default replaces an old change

- **GIVEN** a Mac holding a protect credential guard policy, a watched-path set and an application control snapshot from its old server, each changed by an operator there
- **WHEN** it enrolls with another server, whose policies are untouched defaults with lower epochs and versions
- **THEN** each of the new server's documents replaces the old server's, so the Mac enforces what the new server's console shows
- **AND** a copy of the old server's policy delivered late, from the earlier enrollment, does not replace the new server's
