// A pushed document's order holds within one enrollment of the Mac (issue #1596): one from another enrollment, another server's or
// the same server's after its database was replaced, replaces the stored one whatever its epoch and version.

import Foundation
@testable import EDRExtensionLogic
import XCTest

final class PushScopeTests: XCTestCase {
    // spec:extension-xpc-server/another-enrollment-s-policy-replaces-the-stored-one/the-order-holds-within-an-enrollment
    func testTheRuleOrdersWithinAnEnrollmentAndReplacesAcrossOne() {
        XCTAssertTrue(PushScope.supersedes(enrollment: 2, over: 1, ahead: false), "a later enrollment wins although it is not ahead")
        XCTAssertFalse(PushScope.supersedes(enrollment: 1, over: 2, ahead: true),
                       "an earlier enrollment's copy, delayed or replayed, is refused although it is ahead")
        XCTAssertTrue(PushScope.supersedes(enrollment: 2, over: nil, ahead: false), "a stamp over a document stamped by no agent wins")
        XCTAssertFalse(PushScope.supersedes(enrollment: 1, over: 1, ahead: false), "the same enrollment is ordered as before")
        XCTAssertTrue(PushScope.supersedes(enrollment: 1, over: 1, ahead: true))
        XCTAssertFalse(PushScope.supersedes(enrollment: nil, over: 1, ahead: true),
                       "an unstamped document does not replace a stamped one, which would erase the enrollment boundary")
        XCTAssertTrue(PushScope.supersedes(enrollment: nil, over: nil, ahead: true))
    }

    // spec:extension-xpc-server/another-enrollment-s-policy-replaces-the-stored-one/a-new-server-s-default-replaces-an-old-change
    func testANewServersUntouchedDefaultReplacesTheOldServersChangedPolicy() throws {
        // The old server's protect policy, changed by an operator, so its epoch is a real update time; the new server's default is
        // version 0 at the default revision.
        let old = try XCTUnwrap(CredentialGuardUpdate.decode(Data(
            #"{"version":3,"epoch":1795000000000000,"mode":"protect","credentials":[],"enrollment":1794000000000000000}"#.utf8)))
        let fresh = try XCTUnwrap(CredentialGuardUpdate.decode(Data(
            #"{"version":0,"epoch":1,"mode":"detect","credentials":[],"enrollment":1795100000000000000}"#.utf8)))
        XCTAssertEqual(fresh.enrollment, 1_795_100_000_000_000_000)
        XCTAssertTrue(fresh.supersedes(old), "the new server's default replaces the old server's protect policy")

        let sameEnrollmentOlder = try XCTUnwrap(CredentialGuardUpdate.decode(Data(
            #"{"version":0,"epoch":1,"mode":"detect","credentials":[],"enrollment":1794000000000000000}"#.utf8)))
        XCTAssertFalse(sameEnrollmentOlder.supersedes(old), "within one enrollment an older policy is still turned away")
        XCTAssertFalse(old.supersedes(fresh), "the old server's policy, delivered late, does not roll the new one back")
    }

    // spec:extension-xpc-server/another-enrollment-s-policy-replaces-the-stored-one/a-new-server-s-default-replaces-an-old-change
    func testAWatchedPathSetFromAnotherEnrollmentReplacesTheStoredOne() throws {
        let old = try XCTUnwrap(WatchedPaths.decode(Data(#"{"version":9,"epoch":500,"paths":[],"enrollment":10}"#.utf8)))
        let fresh = try XCTUnwrap(WatchedPaths.decode(Data(#"{"version":0,"epoch":0,"paths":[],"enrollment":20}"#.utf8)))
        XCTAssertTrue(fresh.supersedes(old))
        let unstamped = try XCTUnwrap(WatchedPaths.decode(Data(#"{"version":0,"epoch":0,"paths":[]}"#.utf8)))
        XCTAssertNil(unstamped.enrollment)
        XCTAssertFalse(unstamped.supersedes(old), "an older agent's unstamped set does not cross a stamped one's enrollment")
    }
}

final class ApplicationControlStorePushScopeTests: AppControlStoreTestCase {
    // spec:extension-xpc-server/another-enrollment-s-policy-replaces-the-stored-one/a-new-server-s-default-replaces-an-old-change
    func testASnapshotFromAnotherEnrollmentReplacesTheActiveOneWhateverItsOrder() {
        let store = makeStore()
        store.apply(rawJSON: document(policyID: 1, version: 40, rules: [RuleSpec(type: "BINARY", identifier: "old", ruleID: "old")],
                                      epoch: 900, enrollment: 100))
        store.apply(rawJSON: document(policyID: 1, version: 2, rules: [RuleSpec(type: "BINARY", identifier: "older", ruleID: "older")],
                                      epoch: 10, enrollment: 100))
        XCTAssertNotNil(store.currentSnapshot().binaryRules["old"], "within one enrollment an older snapshot is turned away")

        store.apply(rawJSON: document(policyID: 1, version: 1, rules: [RuleSpec(type: "BINARY", identifier: "new", ruleID: "new")],
                                      epoch: 5, enrollment: 200))
        let snapshot = store.currentSnapshot()
        XCTAssertNotNil(snapshot.binaryRules["new"], "another enrollment's snapshot replaces the active one")
        XCTAssertNil(snapshot.binaryRules["old"])
        XCTAssertEqual(snapshot.enrollment, 200)

        // A late copy from the earlier enrollment is refused even when it names another policy.
        store.apply(rawJSON: document(policyID: 7, version: 90, rules: [RuleSpec(type: "BINARY", identifier: "late", ruleID: "late")],
                                      epoch: 9999, enrollment: 100))
        XCTAssertNil(store.currentSnapshot().binaryRules["late"])
        XCTAssertEqual(store.currentSnapshot().policyID, 1)

        // Within one enrollment, a retarget to another policy still applies.
        store.apply(rawJSON: document(policyID: 8, version: 1, rules: [RuleSpec(type: "BINARY", identifier: "retarget", ruleID: "r")],
                                      epoch: 1, enrollment: 200))
        XCTAssertNotNil(store.currentSnapshot().binaryRules["retarget"])
    }
}
