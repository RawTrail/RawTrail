package operator

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rawtrail/rawtrail/server/detection/api"
	identityapi "github.com/rawtrail/rawtrail/server/identity/api"
	visibilityapi "github.com/rawtrail/rawtrail/server/visibility/api"
)

// fakeSessionTotals answers the summary's reads and records the filters they were made with.
type fakeSessionTotals struct {
	counts       api.AgentSessionCounts
	activity     visibilityapi.ActivitySummary
	tools        []visibilityapi.ToolCallCount
	countsErr    error
	activityErr  error
	toolsErr     error
	counted      []string
	activityRead *visibilityapi.ActivityFilter
	toolsRead    *visibilityapi.AgentToolCallFilter
	usage        visibilityapi.AgentUsageTotals
	usageErr     error
	usageRead    *visibilityapi.AgentToolCallFilter
	usageOwner   *int64
	digest       visibilityapi.ActivityDigest
	digestErr    error
	digestRead   *visibilityapi.DigestFilter
	prompts      int64
	promptsErr   error
	promptsRead  []string
}

// ActivityDigest answers the digest set, or, when none is, an empty one over the filter's span, as the archive reports a span always.
// Either carries the activity totals set, which the archive counts in the digest's pass; activityErr fails that pass as digestErr does.
func (f *fakeSessionTotals) ActivityDigest(_ context.Context, filter visibilityapi.DigestFilter) (visibilityapi.ActivityDigest, error) {
	f.digestRead = &filter
	f.activityRead = &filter.ActivityFilter
	err := cmp.Or(f.digestErr, f.activityErr)
	if f.digest.TimelineBucketNs == 0 {
		return visibilityapi.ActivityDigest{
			Totals: f.activity, Timeline: make([]int64, filter.Buckets), TimelineStartNs: filter.StartNs,
			TimelineBucketNs: (filter.EndNs-filter.StartNs)/int64(filter.Buckets) + 1,
		}, err
	}
	digest := f.digest
	digest.Totals = f.activity
	return digest, err
}

func (f *fakeSessionTotals) AgentPromptCount(_ context.Context, hostID, sessionID string) (int64, error) {
	f.promptsRead = []string{hostID, sessionID}
	return f.prompts, f.promptsErr
}

func (f *fakeSessionTotals) AgentSessionCounts(_ context.Context, hostID, sessionID string) (api.AgentSessionCounts, error) {
	f.counted = []string{hostID, sessionID}
	return f.counts, f.countsErr
}

func (f *fakeSessionTotals) AgentToolCallCounts(
	_ context.Context, filter visibilityapi.AgentToolCallFilter,
) ([]visibilityapi.ToolCallCount, error) {
	f.toolsRead = &filter
	return f.tools, f.toolsErr
}

func (f *fakeSessionTotals) AgentUsageTotals(
	_ context.Context, filter visibilityapi.AgentToolCallFilter, ownerUID int64,
) (visibilityapi.AgentUsageTotals, error) {
	f.usageRead, f.usageOwner = &filter, &ownerUID
	return f.usage, f.usageErr
}

const summaryPath = "/api/hosts/h1/agent-sessions/47abb2a1/summary"

// summaryProject is the project the summary tests' session worked in.
const summaryProject = "/Users/dev/project"

// summarySession is the session the summary tests read: no agent pid, so its scope is its own processes alone.
func summarySession() *fakeSessionLister {
	project := summaryProject
	owner := int64(501)
	return &fakeSessionLister{result: api.AgentSessionResult{Rows: []api.AgentSessionSummary{
		{HostID: "h1", AgentSessionID: "47abb2a1", CWD: &project, FirstSeenNs: 10_000_000_000_000, LastSeenNs: 20_000_000_000_000,
			OwnerUID: &owner},
	}}}
}

// summaryTree is the session's processes as the scoped read returns them: two tool calls, one with a child.
func summaryTree(truncated bool) func(context.Context, string, api.TreeScope, int, bool, int64) (api.ProcessTreeResult, error) {
	return func(_ context.Context, _ string, scope api.TreeScope, _ int, _ bool, _ int64) (api.ProcessTreeResult, error) {
		if scope.AgentSessionID != "47abb2a1" {
			return api.ProcessTreeResult{}, nil
		}
		return api.ProcessTreeResult{Roots: []api.ProcessNode{
			activityNode(1, 501, 1, activityNode(3, 503, 3)), activityNode(2, 502, 2),
		}, Truncated: truncated}, nil
	}
}

func newSummaryServer(
	t *testing.T, svc fakeService, az identityapi.AuthZ, lister AgentSessionLister, totals AgentSessionTotalsReader,
) *httptest.Server {
	t.Helper()
	h := New(svc, az, slog.Default())
	h.SetAgentSessions(lister)
	h.SetAgentToolCalls(&fakeToolCallReader{})
	h.SetActivity(&fakeActivityReader{})
	if totals != nil {
		h.SetAgentSessionTotals(totals)
	}
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func getSummary(t *testing.T, srv *httptest.Server) (int, agentSessionSummaryResponse) {
	t.Helper()
	resp := doGet(t, srv, summaryPath)
	defer resp.Body.Close()
	var out agentSessionSummaryResponse
	if resp.StatusCode == http.StatusOK {
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
	}
	return resp.StatusCode, out
}

// spec:server-rest-api/agent-session-summary/a-session-is-totalled
// spec:server-rest-api/a-session-s-alerts-are-counted-by-rule/a-rule-that-fired-twice-is-listed-first
func TestAgentSessionSummary_Totals(t *testing.T) {
	t.Parallel()
	raised := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	byRule := []api.AlertRuleCount{
		{RuleID: "agent_credential_read", Title: "AI agent read a credential file", Count: 1, Severity: api.SeverityCritical,
			FirstAt: raised, LastAt: raised},
		{RuleID: "suspicious_exec", Title: "Suspicious exec", Count: 2, Severity: api.SeverityHigh, FirstAt: raised, LastAt: raised.Add(time.Hour)},
	}
	totals := &fakeSessionTotals{
		counts: api.AgentSessionCounts{Processes: 3, AlertsBySeverity: map[string]int64{api.SeverityHigh: 2, api.SeverityCritical: 1},
			AlertsByRule: byRule},
		activity: visibilityapi.ActivitySummary{
			Files: visibilityapi.FileTotals{
				ClassTotals: visibilityapi.ClassTotals{Events: 6, Distinct: 4}, ByOperation: map[string]int64{"modify": 5, "create": 1},
			},
			Network: visibilityapi.ClassTotals{Events: 2, Distinct: 1},
			DNS:     visibilityapi.ClassTotals{Events: 1, Distinct: 1},
		},
		tools: []visibilityapi.ToolCallCount{{ToolName: "Read", Count: 4}, {ToolName: "Bash", Count: 2}},
		usage: visibilityapi.AgentUsageTotals{
			Models: []visibilityapi.ModelUsage{{Model: "claude-opus-5-5", Messages: 2, Input: 6, Output: 300, CacheRead: 9000}},
			Modes:  []visibilityapi.ModeUsage{{Mode: "bypassPermissions", Messages: 2, FirstNs: 100, LastNs: 200}},
		},
		prompts: 4,
		digest: visibilityapi.ActivityDigest{
			Directories: []visibilityapi.DirectoryActivity{{Directory: "/src", Paths: 2, ByOperation: map[string]int64{"modify": 5}}},
			Files:       visibilityapi.FileDigest{Changed: 3, OutsideProject: 1, Temporary: 1, AgentFiles: 7},
			Domains:     []visibilityapi.DomainActivity{{Domain: "github.com", Lookups: 1, Connections: 2, New: true}},
			Timeline:    make([]int64, digestBuckets),
			// The commands' processes carry no times, so they start at zero, and the span reaches back to them.
			TimelineStartNs: 0, TimelineBucketNs: 20_000_000_000_000/digestBuckets + 1,
		},
	}
	// Counted from the server's goroutine and read by the test, so atomically.
	var reads atomic.Int64
	tree := summaryTree(false)
	counted := func(ctx context.Context, host string, scope api.TreeScope, limit int, flatten bool, pin int64) (api.ProcessTreeResult, error) {
		reads.Add(1)
		return tree(ctx, host, scope, limit, flatten, pin)
	}
	srv := newSummaryServer(t, fakeService{buildScopedTree: counted}, allowAllAuthZ{}, summarySession(), totals)

	status, got := getSummary(t, srv)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, int64(1), reads.Load(), "one read of the session's processes gives its commands and its activity scope")
	assert.Equal(t, agentSessionSummaryResponse{
		Commands:  2,
		Processes: 3,
		Alerts:    alertTotals{Total: 3, BySeverity: map[string]int64{api.SeverityHigh: 2, api.SeverityCritical: 1}, ByRule: byRule},
		ToolCalls: toolCallTotals{Total: 6, ByTool: totals.tools},
		Activity:  totals.activity,
		Scope:     timelineScope{Applied: true, Processes: 3},
		Usage:     totals.usage,
		Digest: sessionDigest{
			Prompts:         4,
			Programs:        []programCount{{Program: "pb", Count: 1}, {Program: "pc", Count: 1}, {Program: "pd", Count: 1}},
			ActivityDigest:  totals.digest,
			CommandTimeline: append([]int64{2}, make([]int64, digestBuckets-1)...),
		},
	}, got)

	assert.Equal(t, []string{"h1", "47abb2a1"}, totals.counted)
	require.NotNil(t, totals.activityRead)
	assert.Equal(t, []visibilityapi.ProcessGeneration{{PID: 501, PIDVersion: 1}, {PID: 503, PIDVersion: 3}, {PID: 502, PIDVersion: 2}},
		totals.activityRead.Generations, "the activity is counted over the session's processes, as its rollup reads them")
	require.NotNil(t, totals.toolsRead)
	assert.Equal(t, visibilityapi.AgentToolCallFilter{
		HostID: "h1", SessionID: "47abb2a1", Limit: maxToolCalls,
		FromNs: 10_000_000_000_000 - toolCallMargin.Nanoseconds(), ToNs: 20_000_000_000_000 + toolCallMargin.Nanoseconds(),
	}, *totals.toolsRead, "the tool calls are counted over the window the session's tool-call read uses")
	require.NotNil(t, totals.usageRead)
	assert.Equal(t, *totals.toolsRead, *totals.usageRead, "the tokens are totalled over the session the tool calls are")
	require.NotNil(t, totals.usageOwner)
	assert.Equal(t, int64(501), *totals.usageOwner, "only the owner's transcripts count toward the tokens")
	assert.Equal(t, []string{"h1", "47abb2a1"}, totals.promptsRead)
	require.NotNil(t, totals.digestRead)
	assert.Equal(t, visibilityapi.DigestFilter{
		ActivityFilter: *totals.activityRead, Project: summaryProject, StartNs: 0, EndNs: 20_000_000_000_000, Buckets: digestBuckets,
	}, *totals.digestRead, "the digest describes the scope the activity is counted over, across the session's span")
}

// The summary counts the commands its session's commands list lists: two tool calls, the second without a child.
//
// spec:server-rest-api/agent-session-summary-command-total/the-summary-counts-what-the-commands-list-lists
func TestAgentSessionSummary_CountsCommands(t *testing.T) {
	t.Parallel()
	totals := &fakeSessionTotals{counts: api.AgentSessionCounts{AlertsBySeverity: map[string]int64{}}}
	svc := fakeService{buildScopedTree: summaryTree(false)}
	srv := newSummaryServer(t, svc, allowAllAuthZ{}, summarySession(), totals)
	status, got := getSummary(t, srv)
	require.Equal(t, http.StatusOK, status)

	commandsSrv := newCommandsServer(t, svc, &fakeToolCallReader{}, summarySession())
	status, listed := getCommands(t, commandsSrv, "")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, listed.TotalMatched, got.Commands)
	assert.Equal(t, 2, got.Commands)
}

// spec:server-rest-api/agent-session-summary/the-summary-reports-the-reach-of-its-activity
func TestAgentSessionSummary_ReportsReach(t *testing.T) {
	t.Parallel()
	totals := &fakeSessionTotals{counts: api.AgentSessionCounts{AlertsBySeverity: map[string]int64{}}}
	srv := newSummaryServer(t, fakeService{buildScopedTree: summaryTree(true)}, allowAllAuthZ{}, summarySession(), totals)

	status, got := getSummary(t, srv)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, timelineScope{Applied: true, Processes: 3, Truncated: true}, got.Scope)
	assert.Len(t, totals.activityRead.Generations, 3, "counted over the generations read")
}

// spec:server-rest-api/agent-session-summary/an-unknown-session-has-no-summary
func TestAgentSessionSummary_UnknownSession(t *testing.T) {
	t.Parallel()
	totals := &fakeSessionTotals{}
	srv := newSummaryServer(t, fakeService{buildScopedTree: summaryTree(false)}, allowAllAuthZ{}, &fakeSessionLister{}, totals)

	status, _ := getSummary(t, srv)
	assert.Equal(t, http.StatusNotFound, status)
	assert.Nil(t, totals.counted, "nothing is counted")
	assert.Nil(t, totals.activityRead, "nothing is counted")
	assert.Nil(t, totals.toolsRead, "nothing is counted")
}

// spec:server-rest-api/a-session-s-usage-counts-only-from-its-owner/another-user-s-transcript-changes-nothing
//
// A session whose processes have aged out has no owner known, and no transcript can then be trusted to speak for it (issue #1478): its
// usage is not read, and the summary reports none, as its lineage does.
func TestAgentSessionSummary_NoOwnerKnownReportsNoUsage(t *testing.T) {
	t.Parallel()
	lister := summarySession()
	lister.result.Rows[0].OwnerUID = nil
	totals := &fakeSessionTotals{usage: visibilityapi.AgentUsageTotals{
		Models: []visibilityapi.ModelUsage{{Model: "claude-opus-5-5", Messages: 1, Output: 9}},
	}}
	srv := newSummaryServer(t, fakeService{buildScopedTree: summaryTree(false)}, allowAllAuthZ{}, lister, totals)

	status, got := getSummary(t, srv)
	require.Equal(t, http.StatusOK, status)
	assert.Nil(t, totals.usageRead, "no usage is read for a session with no owner known")
	assert.Equal(t, visibilityapi.AgentUsageTotals{Models: []visibilityapi.ModelUsage{}, Modes: []visibilityapi.ModeUsage{}}, got.Usage)
}

func TestAgentSessionSummary_Failures(t *testing.T) {
	t.Parallel()
	boom := errors.New("db down")
	scopeFails := func(context.Context, string, api.TreeScope, int, bool, int64) (api.ProcessTreeResult, error) {
		return api.ProcessTreeResult{}, boom
	}
	for _, tc := range []struct {
		name   string
		az     identityapi.AuthZ
		tree   func(context.Context, string, api.TreeScope, int, bool, int64) (api.ProcessTreeResult, error)
		totals AgentSessionTotalsReader
		want   int
	}{
		{name: "no process read", az: denyAllAuthZ{}, totals: &fakeSessionTotals{}, want: http.StatusForbidden},
		{name: "no totals reader", az: allowAllAuthZ{}, want: http.StatusServiceUnavailable},
		{name: "counts fail", az: allowAllAuthZ{}, totals: &fakeSessionTotals{countsErr: boom}, want: http.StatusInternalServerError},
		{name: "scope fails", az: allowAllAuthZ{}, tree: scopeFails, totals: &fakeSessionTotals{}, want: http.StatusInternalServerError},
		{name: "activity fails", az: allowAllAuthZ{}, totals: &fakeSessionTotals{activityErr: boom}, want: http.StatusInternalServerError},
		{name: "tool calls fail", az: allowAllAuthZ{}, totals: &fakeSessionTotals{toolsErr: boom}, want: http.StatusInternalServerError},
		{name: "usage fails", az: allowAllAuthZ{}, totals: &fakeSessionTotals{usageErr: boom}, want: http.StatusInternalServerError},
		{name: "prompts fail", az: allowAllAuthZ{}, totals: &fakeSessionTotals{promptsErr: boom}, want: http.StatusInternalServerError},
		{name: "digest fails", az: allowAllAuthZ{}, totals: &fakeSessionTotals{digestErr: boom}, want: http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tree := tc.tree
			if tree == nil {
				tree = summaryTree(false)
			}
			srv := newSummaryServer(t, fakeService{buildScopedTree: tree}, tc.az, summarySession(), tc.totals)
			status, _ := getSummary(t, srv)
			assert.Equal(t, tc.want, status)
		})
	}
}

// rendezvousTotals is a session's totals whose every read waits until all of them have started, so a Summary that made its reads
// one after another would wait on the first for ever; each wait gives up after a while and records that it did.
type rendezvousTotals struct {
	*fakeSessionTotals
	arrived  sync.WaitGroup
	all      chan struct{}
	gaveUp   atomic.Bool
	waitFor  time.Duration
	startAll sync.Once
}

func newRendezvousTotals(reads int) *rendezvousTotals {
	r := &rendezvousTotals{fakeSessionTotals: &fakeSessionTotals{}, all: make(chan struct{}), waitFor: 5 * time.Second}
	r.arrived.Add(reads)
	return r
}

func (r *rendezvousTotals) arrive() {
	r.arrived.Done()
	r.startAll.Do(func() {
		go func() {
			r.arrived.Wait()
			close(r.all)
		}()
	})
	select {
	case <-r.all:
	case <-time.After(r.waitFor):
		r.gaveUp.Store(true)
	}
}

func (r *rendezvousTotals) AgentSessionCounts(ctx context.Context, hostID, sessionID string) (api.AgentSessionCounts, error) {
	r.arrive()
	return r.fakeSessionTotals.AgentSessionCounts(ctx, hostID, sessionID)
}

func (r *rendezvousTotals) AgentToolCallCounts(
	ctx context.Context, filter visibilityapi.AgentToolCallFilter,
) ([]visibilityapi.ToolCallCount, error) {
	r.arrive()
	return r.fakeSessionTotals.AgentToolCallCounts(ctx, filter)
}

func (r *rendezvousTotals) AgentUsageTotals(
	ctx context.Context, filter visibilityapi.AgentToolCallFilter, ownerUID int64,
) (visibilityapi.AgentUsageTotals, error) {
	r.arrive()
	return r.fakeSessionTotals.AgentUsageTotals(ctx, filter, ownerUID)
}

func (r *rendezvousTotals) AgentPromptCount(ctx context.Context, hostID, sessionID string) (int64, error) {
	r.arrive()
	return r.fakeSessionTotals.AgentPromptCount(ctx, hostID, sessionID)
}

func (r *rendezvousTotals) ActivityDigest(ctx context.Context, filter visibilityapi.DigestFilter) (visibilityapi.ActivityDigest, error) {
	r.arrive()
	return r.fakeSessionTotals.ActivityDigest(ctx, filter)
}

// spec:server-rest-api/a-session-summary-s-reads-run-together/the-reads-that-do-not-need-the-session-s-processes-run-beside-them
//
// TestAgentSessionSummary_ReadsRunTogether pins that a Summary waits for its slowest read, not for the sum of them: on dogfood a long
// session's Summary made its archive reads one after another and took 11 s (issue #1550).
func TestAgentSessionSummary_ReadsRunTogether(t *testing.T) {
	t.Parallel()
	// The counts, the tool calls, the usage, the prompts and the digest.
	totals := newRendezvousTotals(5)
	srv := newSummaryServer(t, fakeService{buildScopedTree: summaryTree(false)}, allowAllAuthZ{}, summarySession(), totals)
	status, _ := getSummary(t, srv)
	require.Equal(t, http.StatusOK, status)
	assert.False(t, totals.gaveUp.Load(), "every read started before any finished")
}
