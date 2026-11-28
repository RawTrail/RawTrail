package mysql

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/rawtrail/rawtrail/server/detection/api"
	visibilityapi "github.com/rawtrail/rawtrail/server/visibility/api"
)

// sessionCursor is the keyset position of the sessions list: the last row of the previous page by its sort key. Session ids are the
// agent's own strings and can hold any separator, so the cursor is JSON rather than a delimited pair.
type sessionCursor struct {
	LastSeenNs int64  `json:"l"`
	HostID     string `json:"h"`
	SessionID  string `json:"s"`
}

func encodeSessionCursor(c sessionCursor) string {
	raw, err := json.Marshal(c)
	if err != nil {
		panic(err) // unreachable: a struct of an int and two strings always marshals
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeSessionCursor(token string) (sessionCursor, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return sessionCursor{}, fmt.Errorf("%w: not base64url: %w", api.ErrInvalidCursor, err)
	}
	var c sessionCursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return sessionCursor{}, fmt.Errorf("%w: not a session cursor: %w", api.ErrInvalidCursor, err)
	}
	// JSON leaves a missing member at its zero value, and no row has a zero last-seen or an empty host or session, so a cursor
	// missing any of them names no position: reject it rather than page from nowhere.
	if c.LastSeenNs <= 0 || c.HostID == "" || c.SessionID == "" {
		return sessionCursor{}, fmt.Errorf("%w: incomplete session cursor", api.ErrInvalidCursor)
	}
	return c, nil
}

// GetAgentSessionLedBy implements api.GraphReader (issue #1589). The host_id prefix of the primary key bounds the read to one host's
// sessions, and it runs only for a credential read by a process with no session of its own, so it needs no index of its own.
func (s *Store) GetAgentSessionLedBy(ctx context.Context, agent api.Process, atNs int64) (string, error) {
	startNs := agent.ForkTimeNs
	if agent.ExecTimeNs != nil {
		startNs = *agent.ExecTimeNs
	}
	var ids []string
	if err := s.db.SelectContext(ctx, &ids, `
		SELECT agent_session_id FROM agent_sessions
		WHERE host_id = ? AND agent_pid = ? AND first_seen_ns BETWEEN ? AND ?
		ORDER BY first_seen_ns DESC LIMIT 1`, agent.HostID, agent.PID, startNs, atNs); err != nil {
		return "", fmt.Errorf("agent session led by pid %d: %w", agent.PID, err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// GetAgentSession reads one session's record without its process and alert counts, which a caller that needs only the agent's pid
// or the session's time span should not pay for (issue #1334). It returns nil when the host holds no such session.
func (s *Store) GetAgentSession(ctx context.Context, hostID, sessionID string) (*api.AgentSessionSummary, error) {
	var rows []api.AgentSessionSummary
	if err := s.db.SelectContext(ctx, &rows, `
		SELECT host_id, agent_session_id, agent_name, agent_version, agent_pid, cwd, first_seen_ns, last_seen_ns,
			`+sessionOwnerUID+` AS owner_uid
		FROM agent_sessions WHERE host_id = ? AND agent_session_id = ?`, hostID, sessionID,
	); err != nil {
		return nil, fmt.Errorf("get agent session: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

// AgentSessionCounts counts one session's retained processes and the alerts raised on them by severity (issue #1422) and by rule
// (issue #1572), as the sessions list counts them, both served by idx_processes_host_agent_session_fork. The counts are the server's,
// not a capped read of the alerts, so a session with thousands of alerts still reports every rule's true count.
func (s *Store) AgentSessionCounts(ctx context.Context, hostID, sessionID string) (api.AgentSessionCounts, error) {
	out := api.AgentSessionCounts{AlertsBySeverity: map[string]int64{}, AlertsByRule: []api.AlertRuleCount{}}
	if err := s.db.GetContext(ctx, &out.Processes,
		`SELECT COUNT(*) FROM processes WHERE host_id = ? AND agent_session_id = ?`, hostID, sessionID); err != nil {
		return api.AgentSessionCounts{}, fmt.Errorf("count session processes: %w", err)
	}
	var groups []struct {
		RuleID   string    `db:"rule_id"`
		Severity string    `db:"severity"`
		Title    string    `db:"title"`
		N        int64     `db:"n"`
		FirstAt  time.Time `db:"first_at"`
		LastAt   time.Time `db:"last_at"`
	}
	// An alert's session is its own when it carries one (issue #1589), and its process's otherwise: two indexed reads, kept apart so
	// neither has to scan the host's alerts.
	if err := s.db.SelectContext(ctx, &groups, `
		SELECT rule_id, severity, MAX(title) AS title, COUNT(*) AS n, MIN(created_at) AS first_at, MAX(created_at) AS last_at FROM (
			SELECT a.rule_id, a.severity, a.title, a.created_at FROM alerts a
			WHERE a.host_id = ? AND a.agent_session_id = ? AND a.disposition = ?
			UNION ALL
			SELECT a.rule_id, a.severity, a.title, a.created_at FROM alerts a JOIN processes p ON p.id = a.process_id
			WHERE p.host_id = ? AND p.agent_session_id = ? AND a.disposition = ? AND a.agent_session_id IS NULL
		) AS session_alerts
		GROUP BY rule_id, severity`, hostID, sessionID, api.AlertDispositionAlert, hostID, sessionID, api.AlertDispositionAlert); err != nil {
		return api.AgentSessionCounts{}, fmt.Errorf("count session alerts by rule: %w", err)
	}
	byRule := map[string]*api.AlertRuleCount{}
	for _, g := range groups {
		out.AlertsBySeverity[g.Severity] += g.N
		r, ok := byRule[g.RuleID]
		if !ok {
			r = &api.AlertRuleCount{RuleID: g.RuleID, Title: g.Title, Severity: g.Severity, FirstAt: g.FirstAt.UTC(), LastAt: g.LastAt.UTC()}
			byRule[g.RuleID] = r
		} else if api.RiskOf(g.Severity) > api.RiskOf(r.Severity) {
			r.Severity = g.Severity
		}
		r.Count += g.N
		if g.FirstAt.Before(r.FirstAt) {
			r.FirstAt = g.FirstAt.UTC()
		}
		if g.LastAt.After(r.LastAt) {
			r.LastAt, r.Title = g.LastAt.UTC(), g.Title
		}
	}
	for _, r := range byRule {
		out.AlertsByRule = append(out.AlertsByRule, *r)
	}
	slices.SortFunc(out.AlertsByRule, func(a, b api.AlertRuleCount) int {
		return cmp.Or(cmp.Compare(a.Count, b.Count), cmp.Compare(api.RiskOf(b.Severity), api.RiskOf(a.Severity)), cmp.Compare(a.RuleID, b.RuleID))
	})
	return out, nil
}

// sessionOwnerUID is an agent_sessions row's owner: the uid of its earliest retained process, which the kernel stamped (issue #1478).
// NULL once the session's processes have aged out. The one definition the session read, the list and its bypass mark share. The index
// is forced: given ORDER BY ... LIMIT 1, MySQL walks idx_processes_fork_id across every host's processes instead, which on a 15M-row
// table held the sessions list past the server's write timeout, and never ended for a session with no process left to find. The ORDER
// BY names the whole index key, though the first two columns are fixed: ordered by fork_time_ns alone, MySQL sorts every one of the
// session's processes in this correlated form rather than reading them in index order, which held a page with a 762,084-process
// session past the write timeout (issue #1544).
const sessionOwnerUID = `(SELECT p.uid FROM processes p FORCE INDEX (idx_processes_host_agent_session_fork)
	WHERE p.host_id = agent_sessions.host_id AND p.agent_session_id = agent_sessions.agent_session_id AND p.uid IS NOT NULL
	ORDER BY p.host_id, p.agent_session_id, p.fork_time_ns, p.id LIMIT 1)`

// sessionBypassed says an agent_sessions row's session ran in the bypassPermissions mode (issue #1427), by a line from its owner's
// transcript (issue #1478), a point lookup on agent_session_bypass's primary key. A session with no owner known is not marked.
const sessionBypassed = `EXISTS (SELECT 1 FROM agent_session_bypass b
	WHERE b.host_id = agent_sessions.host_id AND b.agent_session_id = agent_sessions.agent_session_id AND b.uid = ` +
	sessionOwnerUID + `)`

// AlertedProcesses lists which of the given process rows an alert, not a monitor record, was raised on (issue #1443), in chunks of
// processUpdateChunk rows. A command's processes include what launchd started for it, which carries no session marker, so they are
// asked for by row rather than by session.
func (s *Store) AlertedProcesses(ctx context.Context, processIDs []int64) ([]int64, error) {
	var out []int64
	for start := 0; start < len(processIDs); start += processUpdateChunk {
		chunk := processIDs[start:min(start+processUpdateChunk, len(processIDs))]
		query, args, err := sqlx.In(`SELECT DISTINCT process_id FROM alerts WHERE process_id IN (?) AND disposition = ?`,
			chunk, api.AlertDispositionAlert)
		if err != nil {
			return nil, fmt.Errorf("build alerted processes query: %w", err)
		}
		var ids []int64
		if err := s.db.SelectContext(ctx, &ids, s.db.Rebind(query), args...); err != nil {
			return nil, fmt.Errorf("list alerted processes: %w", err)
		}
		out = append(out, ids...)
	}
	return out, nil
}

// ListAgentSessions returns one page of agent sessions (issue #1283), most recently active first, keyset-paged on (last_seen_ns,
// host_id, agent_session_id), which is idx_agent_sessions_last_seen's order (InnoDB appends the primary key), so a page reads only
// its rows. Each row carries its process and alert counts, read with one grouped query each over the page's sessions rather than one
// per row.
func (s *Store) ListAgentSessions(
	ctx context.Context, filter api.AgentSessionFilter, cursor string, limit int,
) (api.AgentSessionResult, error) {
	limit = max(limit, 1)
	where, args := []string{"1=1"}, []any{}
	if filter.HostID != "" {
		where, args = append(where, "host_id = ?"), append(args, filter.HostID)
	}
	if filter.AgentSessionID != "" {
		where, args = append(where, "agent_session_id = ?"), append(args, filter.AgentSessionID)
	}
	if filter.AgentName != "" {
		where, args = append(where, "agent_name = ?"), append(args, filter.AgentName)
	}
	if filter.FromNs > 0 {
		where, args = append(where, "last_seen_ns >= ?"), append(args, filter.FromNs)
	}
	if filter.ToNs > 0 {
		where, args = append(where, "first_seen_ns <= ?"), append(args, filter.ToNs)
	}
	if filter.Bypass {
		where = append(where, sessionBypassed)
	}
	var total int64
	if err := s.db.GetContext(ctx, &total, "SELECT COUNT(*) FROM agent_sessions WHERE "+strings.Join(where, " AND "), args...); err != nil {
		return api.AgentSessionResult{}, fmt.Errorf("count agent sessions: %w", err)
	}
	if cursor != "" {
		c, err := decodeSessionCursor(cursor)
		if err != nil {
			return api.AgentSessionResult{}, err
		}
		where, args = append(where, "(last_seen_ns, host_id, agent_session_id) < (?, ?, ?)"), append(args, c.LastSeenNs, c.HostID, c.SessionID)
	}
	var rows []api.AgentSessionSummary
	if err := s.db.SelectContext(ctx, &rows, `
		SELECT host_id, agent_session_id, agent_name, agent_version, agent_pid, cwd, first_seen_ns, last_seen_ns,
			`+sessionOwnerUID+` AS owner_uid, `+sessionBypassed+` AS bypass
		FROM agent_sessions WHERE `+strings.Join(where, " AND ")+`
		ORDER BY last_seen_ns DESC, host_id DESC, agent_session_id DESC
		LIMIT ?`, append(args, limit+1)...,
	); err != nil {
		return api.AgentSessionResult{}, fmt.Errorf("list agent sessions: %w", err)
	}
	result := api.AgentSessionResult{TotalMatched: total}
	if len(rows) > limit {
		last := rows[limit-1]
		result.NextCursor = encodeSessionCursor(sessionCursor{LastSeenNs: last.LastSeenNs, HostID: last.HostID, SessionID: last.AgentSessionID})
		rows = rows[:limit]
	}
	if err := s.countSessionActivity(ctx, rows); err != nil {
		return api.AgentSessionResult{}, err
	}
	s.fillSessionTokens(ctx, rows)
	result.Rows = rows
	return result, nil
}

// sessionTokensTimeout bounds the sessions list's token read, so a stalled event archive delays the list by seconds rather than
// holding it past the server's write timeout.
const sessionTokensTimeout = 3 * time.Second

// fillSessionTokens fills each row's token total from the event archive with one read over the page's sessions. The list is served
// from MySQL, so an archive that cannot be read in time leaves the totals out rather than failing the list.
func (s *Store) fillSessionTokens(ctx context.Context, rows []api.AgentSessionSummary) {
	if len(rows) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, sessionTokensTimeout)
	defer cancel()
	// A session's tokens are counted from its owner's transcripts (issue #1478); a session whose owner is no longer known has none.
	refs := make([]visibilityapi.AgentSessionRef, 0, len(rows))
	at := make([]int, 0, len(rows))
	for i, r := range rows {
		if r.OwnerUID != nil {
			refs = append(refs, visibilityapi.AgentSessionRef{HostID: r.HostID, SessionID: r.AgentSessionID, OwnerUID: *r.OwnerUID})
			at = append(at, i)
		}
	}
	if len(refs) == 0 {
		return
	}
	tokens, err := s.archive.AgentSessionTokens(ctx, refs)
	if err != nil {
		s.logger.WarnContext(ctx, "agent sessions list: token totals unavailable", "err", err)
		return
	}
	for k, ref := range refs {
		if t, ok := tokens[ref]; ok {
			rows[at[k]].Tokens, rows[at[k]].CacheReadTokens = &t.Tokens, &t.CacheRead
		}
	}
}

// sessionListProcessCountBound is how far the sessions list counts each listed session's processes. A count reads the session's whole
// index range, so an unbounded one grew with the session: on a dogfood page holding a 762,084-process session the counts read 2.2M
// index entries and took 9.5 s (issue #1547). Past the bound a row reports the bound and says it is capped.
const sessionListProcessCountBound = 10000

// countSessionActivity fills each row's process and alert counts over the page's sessions, both served by
// idx_processes_host_agent_session_fork.
func (s *Store) countSessionActivity(ctx context.Context, rows []api.AgentSessionSummary) error {
	if len(rows) == 0 {
		return nil
	}
	if err := s.countSessionProcesses(ctx, rows); err != nil {
		return err
	}
	keys := make([]string, 0, len(rows))
	args := make([]any, 0, len(rows)*2+1)
	index := make(map[[2]string]int, len(rows))
	for i, r := range rows {
		keys = append(keys, "(?, ?)")
		args = append(args, r.HostID, r.AgentSessionID)
		index[[2]string{r.HostID, r.AgentSessionID}] = i
	}
	var alerts []struct {
		HostID    string `db:"host_id"`
		SessionID string `db:"agent_session_id"`
		N         int64  `db:"n"`
	}
	// An alert's session is its own when it carries one (issue #1589), and its process's otherwise, as AgentSessionCounts counts.
	in := strings.Join(keys, ", ")
	queryArgs := append(append(append(append([]any{}, args...), api.AlertDispositionAlert), args...), api.AlertDispositionAlert)
	if err := s.db.SelectContext(ctx, &alerts, `
		SELECT host_id, agent_session_id, COUNT(*) AS n FROM (
			SELECT a.host_id, a.agent_session_id FROM alerts a
			WHERE (a.host_id, a.agent_session_id) IN (`+in+`) AND a.disposition = ?
			UNION ALL
			SELECT p.host_id, p.agent_session_id FROM alerts a JOIN processes p ON p.id = a.process_id
			WHERE (p.host_id, p.agent_session_id) IN (`+in+`) AND a.disposition = ? AND a.agent_session_id IS NULL
		) AS session_alerts
		GROUP BY host_id, agent_session_id`, queryArgs...); err != nil {
		return fmt.Errorf("count session alerts: %w", err)
	}
	for _, c := range alerts {
		rows[index[[2]string{c.HostID, c.SessionID}]].AlertCount = c.N
	}
	return nil
}

// sessionProcessCountsSQL is countSessionProcesses' statement for n sessions, each bound to its position, host, session id and the
// count's limit.
func sessionProcessCountsSQL(n int) string {
	const part = `SELECT ? AS i, COUNT(*) AS n FROM (SELECT 1 FROM processes WHERE host_id = ? AND agent_session_id = ? LIMIT ?) AS bounded`
	return strings.TrimSuffix(strings.Repeat(part+" UNION ALL ", n), " UNION ALL ")
}

// countSessionProcesses fills each row's process count in one statement: a count per session, each reading at most
// sessionListProcessCountBound+1 entries of the session's index range, so a page costs the same however large its sessions are.
func (s *Store) countSessionProcesses(ctx context.Context, rows []api.AgentSessionSummary) error {
	args := make([]any, 0, len(rows)*4)
	for i, r := range rows {
		args = append(args, i, r.HostID, r.AgentSessionID, sessionListProcessCountBound+1)
	}
	var counts []struct {
		I int   `db:"i"`
		N int64 `db:"n"`
	}
	if err := s.db.SelectContext(ctx, &counts, sessionProcessCountsSQL(len(rows)), args...); err != nil {
		return fmt.Errorf("count session processes: %w", err)
	}
	for _, c := range counts {
		rows[c.I].ProcessCount = min(c.N, sessionListProcessCountBound)
		rows[c.I].ProcessCountCapped = c.N > sessionListProcessCountBound
	}
	return nil
}
