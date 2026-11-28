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
/// cannot roll the new server's policy back. The stamp is the Mac's own clock at each enrollment, one clock for every server, so moving
/// back to a previous server enrolls again, later.
///
/// Between stamped and unstamped documents (an agent older than the stamp): a first stamp replaces an unstamped document, as a later
/// enrollment does, and an unstamped document never replaces a stamped one, which would erase the boundary that keeps an earlier
/// enrollment's copies out. Two unstamped documents are ordered as before.
enum PushScope {
    /// supersedes reports whether a document stamped with `enrollment` replaces one stamped with `current`, given whether it is
    /// ahead of it in PushOrder.
    static func supersedes(enrollment: Int64?, over current: Int64?, ahead: Bool) -> Bool {
        switch (enrollment, current) {
        case (nil, nil):
            return ahead
        case (.some, nil):
            return true
        case (nil, .some):
            return false
        case let (.some(incoming), .some(stored)):
            return incoming == stored ? ahead : incoming > stored
        }
    }
}
