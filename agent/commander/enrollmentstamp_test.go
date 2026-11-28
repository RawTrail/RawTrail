package commander

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spec:agent-command-executor/forwarded-policies-carry-the-enrollment-they-arrived-under/each-policy-is-stamped-with-the-enrollment
//
// Every policy the agent forwards to the extension carries the enrollment it arrived under (issue #1596), so the extension can tell a
// new server's policy from an old server's however they order. The rest of the document reaches the extension as the server sent it.
func TestStampEnrollment_StampsEachPolicyWithTheEnrollment(t *testing.T) {
	t.Parallel()
	enrolled := time.Date(2026, 11, 20, 14, 56, 4, 123456789, time.UTC)
	inner := &recordingExtensionSender{}
	sender := StampEnrollment(inner, func() time.Time { return enrolled })

	require.NoError(t, sender.SendCredentialGuard([]byte(`{"version":3,"epoch":17,"mode":"protect","credentials":[]}`)))
	require.NoError(t, sender.SendWatchedPaths([]byte(`{"version":2,"paths":[{"path":"/etc/hosts","match":"literal"}]}`)))
	require.NoError(t, sender.SendApplicationControl([]byte(`{"policy_id":1,"policy_version":9,"rules":[]}`)))

	cases := []struct {
		name string
		sent [][]byte
		keep map[string]any
	}{
		{"credential guard", inner.guard, map[string]any{"version": 3.0, "epoch": 17.0, "mode": "protect"}},
		{"watched paths", inner.watched, map[string]any{"version": 2.0}},
		{"application control", inner.sent, map[string]any{"policy_id": 1.0, "policy_version": 9.0}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Len(t, tc.sent, 1)
			var got map[string]any
			require.NoError(t, json.Unmarshal(tc.sent[0], &got))
			var stamp int64
			require.NoError(t, json.Unmarshal(json.RawMessage(mustRaw(t, tc.sent[0], "enrollment")), &stamp))
			assert.Equal(t, enrolled.UnixNano(), stamp, "the enrollment, to the nanosecond")
			for k, v := range tc.keep {
				assert.Equal(t, v, got[k], k)
			}
		})
	}
}

func TestStampEnrollment_LeavesAPolicyUnstampedWithoutAnEnrollmentTime(t *testing.T) {
	t.Parallel()
	inner := &recordingExtensionSender{}
	sender := StampEnrollment(inner, func() time.Time { return time.Time{} })
	payload := []byte(`{"version":3,"mode":"detect","credentials":[]}`)
	require.NoError(t, sender.SendCredentialGuard(payload))
	require.Len(t, inner.guard, 1)
	assert.JSONEq(t, string(payload), string(inner.guard[0]), "a state file with no enrollment time forwards the policy as it came")
}

// mustRaw is one member of a JSON object, as its raw text.
func mustRaw(t *testing.T, doc []byte, key string) []byte {
	t.Helper()
	var members map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(doc, &members))
	raw, ok := members[key]
	require.True(t, ok, "%s is present", key)
	return raw
}
