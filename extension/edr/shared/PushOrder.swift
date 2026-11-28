import Foundation

/// PushOrder is how the extensions order a document the server pushes: by epoch, the server's update time for it in Unix microseconds,
/// then by version. The server forces each update time past the one in its database, so epoch orders every document that database
/// issues, and after a restore sends version backwards the next document is ahead once the database clock is past any epoch the
/// restore lost. Version breaks a tie, which is what orders documents from a server that sends no epoch.
///
/// One definition for the application-control snapshot, the watched-path set and the network containment state, so the three cannot
/// drift apart on what "newer" means.
struct PushOrder: Comparable, Sendable {
    let epoch: Int64
    let version: Int64

    static func < (lhs: PushOrder, rhs: PushOrder) -> Bool {
        (lhs.epoch, lhs.version) < (rhs.epoch, rhs.version)
    }
}

/// PushScope is which of this Mac's enrollments a pushed document came under (issue #1596): the agent stamps each policy it forwards
/// with the time of the enrollment it held when the server sent it.
///
/// PushOrder orders only the documents one server's database issues. A Mac that moves to another server, or whose server's database
/// is replaced, would otherwise keep the old document whenever its epoch is ahead, which an operator's change on the old server always
/// is over the new server's untouched default. So a document from a later enrollment replaces the stored one whatever its order, and
/// one from an earlier enrollment, a copy delayed or replayed from before the Mac enrolled again, is refused whatever its order, so it
/// cannot roll the new server's policy back. Enrollment times only move forward: each enrollment is stamped with the server's time
/// when it happened, so moving back to a previous server enrolls again, later. One that names no enrollment, from an agent older than
/// the stamp, is ordered as before, and so is any document over one that names none.
enum PushScope {
    /// supersedes reports whether a document stamped with `enrollment` replaces one stamped with `current`, given whether it is
    /// ahead of it in PushOrder.
    static func supersedes(enrollment: Int64?, over current: Int64?, ahead: Bool) -> Bool {
        guard let enrollment, let current else {
            // A first stamp over an unstamped document comes from the agent's current enrollment; it wins as a later one does.
            return enrollment != nil || ahead
        }
        if enrollment != current {
            return enrollment > current
        }
        return ahead
    }
}
