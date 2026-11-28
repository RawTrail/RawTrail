//go:build integration

// A session summary's process and alert counts (issue #1422): the session's retained processes and the alerts raised on them by
// severity, as the sessions list counts them.

package tests

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rawtrail/rawtrail/server/detection/api"
)

// spec:server-rest-api/agent-session-summary/a-session-is-totalled
func TestAgentSessionCounts(t *testing.T) {
	t.Parallel()
	store, _ := openProcessStore(t)
	procs := seedSessionProcesses(t, store, "host-a", "s1", 3)
	other := seedSessionProcesses(t, store, "host-a", "s2", 1)
	elsewhere := seedSessionProcesses(t, store, "host-b", "s1", 1)
	alerts := []struct {
		process     int64
		severity    string
		disposition api.AlertDisposition
	}{
		{procs[0], api.SeverityHigh, api.AlertDispositionAlert},
		{procs[1], api.SeverityHigh, api.AlertDispositionAlert},
		{procs[2], api.SeverityCritical, api.AlertDispositionAlert},
		{procs[2], api.SeverityLow, api.AlertDispositionMonitor},
		{other[0], api.SeverityMedium, api.AlertDispositionAlert},
		{elsewhere[0], api.SeverityMedium, api.AlertDispositionAlert},
	}
	for i, a := range alerts {
		host := "host-a"
		if a.process == elsewhere[0] {
			host = "host-b"
		}
		_, _, err := store.InsertAlert(t.Context(), api.Alert{HostID: host, RuleID: "r" + strconv.Itoa(i), Source: api.AlertSourceDetection,
			Severity: a.severity, Title: "t", Description: "d", ProcessID: a.process, Subject: "proc:" + strconv.Itoa(i),
			Disposition: a.disposition}, nil)
		require.NoError(t, err)
	}

	got, err := store.AgentSessionCounts(t.Context(), "host-a", "s1")
	require.NoError(t, err)
	assert.Equal(t, int64(3), got.Processes)
	assert.Equal(t, map[string]int64{api.SeverityHigh: 2, api.SeverityCritical: 1}, got.AlertsBySeverity,
		"the monitor record, the other session's alert and the other host's are not counted")
	assert.Equal(t, []string{"r2", "r0", "r1"}, ruleIDs(got.AlertsByRule), "one alert each, so the critical rule leads")

	t.Run("a session with no processes counts nothing", func(t *testing.T) {
		t.Parallel()
		none, err := store.AgentSessionCounts(t.Context(), "host-a", "missing")
		require.NoError(t, err)
		assert.Equal(t, api.AgentSessionCounts{AlertsBySeverity: map[string]int64{}, AlertsByRule: []api.AlertRuleCount{}}, none)
	})
}

// spec:server-rest-api/a-session-s-alerts-are-counted-by-rule/a-rule-that-fired-twice-is-listed-first
//
// A session's alerts by rule (issue #1572), counted by the server rather than from a capped read of the alerts: a rule that fired
// twice is listed before one that fired many times, with its highest severity and the span its alerts cover.
func TestAgentSessionCounts_ByRule(t *testing.T) {
	t.Parallel()
	store, _ := openProcessStore(t)
	procs := seedSessionProcesses(t, store, "host-r", "s1", 8)
	raise := func(process int64, rule, severity string, n int) {
		_, _, err := store.InsertAlert(t.Context(), api.Alert{HostID: "host-r", RuleID: rule, Source: api.AlertSourceDetection,
			Severity: severity, Title: rule + " title", Description: "d", ProcessID: process, Subject: "proc:" + strconv.Itoa(n),
			Disposition: api.AlertDispositionAlert}, nil)
		require.NoError(t, err)
	}
	for i := range 6 {
		raise(procs[i], "suspicious_exec", api.SeverityHigh, i)
	}
	raise(procs[6], "agent_credential_read", api.SeverityMedium, 6)
	raise(procs[7], "agent_credential_read", api.SeverityCritical, 7)

	got, err := store.AgentSessionCounts(t.Context(), "host-r", "s1")
	require.NoError(t, err)
	require.Len(t, got.AlertsByRule, 2)
	rare, common := got.AlertsByRule[0], got.AlertsByRule[1]
	assert.Equal(t, "agent_credential_read", rare.RuleID, "the rule that fired twice is listed first")
	assert.Equal(t, int64(2), rare.Count)
	assert.Equal(t, api.SeverityCritical, rare.Severity, "its highest severity, not its first")
	assert.Equal(t, "agent_credential_read title", rare.Title)
	assert.False(t, rare.FirstAt.IsZero())
	assert.False(t, rare.LastAt.Before(rare.FirstAt))
	assert.Equal(t, "suspicious_exec", common.RuleID)
	assert.Equal(t, int64(6), common.Count)
	assert.Equal(t, map[string]int64{api.SeverityHigh: 6, api.SeverityMedium: 1, api.SeverityCritical: 1}, got.AlertsBySeverity)
}

// ruleIDs is the rules of a session's alert counts, in order.
func ruleIDs(rules []api.AlertRuleCount) []string {
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		out = append(out, r.RuleID)
	}
	return out
}
