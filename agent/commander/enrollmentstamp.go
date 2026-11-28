package commander

import (
	"encoding/json"
	"strconv"
	"time"
)

// StampEnrollment wraps sender so each policy it forwards to the extension carries `enrollment`: the time, in Unix nanoseconds and by
// this host's own clock, of the enrollment the agent held when the server sent it (issue #1596).
//
// The extension orders a pushed policy by its epoch and version, which order only what one server's database issues. When the Mac
// moves to another server, or its server's database is replaced, the agent enrolls again and the time changes, and the extension then
// lets the new server's policy replace the stored one however they order (PushScope). The stamp is taken when the policy is sent, so a
// copy the receiver holds to replay to a late extension keeps the enrollment it arrived under, and a replay of an old server's policy
// cannot pass as the new one's.
//
// A state file written before the agent recorded its enrollment time gives a zero time, and the policy is forwarded unstamped, to be
// ordered as before.
func StampEnrollment(sender ExtensionSender, enrolledAt func() time.Time) ExtensionSender {
	return enrollmentStamper{inner: sender, enrolledAt: enrolledAt}
}

type enrollmentStamper struct {
	inner      ExtensionSender
	enrolledAt func() time.Time
}

func (s enrollmentStamper) SendApplicationControl(payload []byte) error {
	return s.inner.SendApplicationControl(s.stamp(payload))
}

func (s enrollmentStamper) SendWatchedPaths(payload []byte) error {
	return s.inner.SendWatchedPaths(s.stamp(payload))
}

func (s enrollmentStamper) SendCredentialGuard(payload []byte) error {
	return s.inner.SendCredentialGuard(s.stamp(payload))
}

// stamp adds the enrollment to a policy document. The executor validated the document as a JSON object before sending it, so the
// decode cannot fail on what reaches here; one that did would be forwarded as it came rather than lost.
func (s enrollmentStamper) stamp(payload []byte) []byte {
	at := s.enrolledAt()
	if at.IsZero() {
		return payload
	}
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal(payload, &doc); err != nil {
		return payload
	}
	doc["enrollment"] = json.RawMessage(strconv.FormatInt(at.UnixNano(), 10))
	out, err := json.Marshal(doc)
	if err != nil {
		return payload
	}
	return out
}
