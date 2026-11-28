//go:build integration

// The sessions list's token totals (issue #1427): each row's tokens, read from the event archive in one read over the page.

package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/rawtrail/rawtrail/server/detection/api"
	"github.com/rawtrail/rawtrail/server/detection/internal/mysql"
	detectiontestkit "github.com/rawtrail/rawtrail/server/detection/testkit"
	"github.com/rawtrail/rawtrail/server/testdb/full"
	visibilityapi "github.com/rawtrail/rawtrail/server/visibility/api"
)

// failingTokens is an archive whose token read fails, as an unreachable ClickHouse does.
type failingTokens struct{ visibilityapi.EventArchive }

func (failingTokens) AgentSessionTokens(
	context.Context, []visibilityapi.AgentSessionRef,
) (map[visibilityapi.AgentSessionRef]visibilityapi.SessionTokens, error) {
	return nil, errors.New("clickhouse unreachable")
}

// stalledTokens is an archive whose token read never returns until its context ends, as a stalled ClickHouse does.
type stalledTokens struct{ visibilityapi.EventArchive }

func (stalledTokens) AgentSessionTokens(
	ctx context.Context, _ []visibilityapi.AgentSessionRef,
) (map[visibilityapi.AgentSessionRef]visibilityapi.SessionTokens, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// spec:server-rest-api/sessions-list-token-total/each-session-is-listed-with-its-tokens
// spec:server-rest-api/sessions-list-token-total/cache-reads-are-listed-apart-from-the-total
func TestAgentSessionsList_Tokens(t *testing.T) {
	t.Parallel()
	db := full.Open(t)
	archive := detectiontestkit.NewMemArchive()
	host := "tokens-list"
	require.NoError(t, archive.Insert(t.Context(), rewriteHost([]api.Event{
		usage("t-one", 1000, sessionOne, "auto", ""),
		usage("t-one-b", 2000, sessionOne, "bypassPermissions", ""),
		// A long session's message: its cache read is the whole context so far, most of every message's tokens (issue #1578).
		lineageEvt("t-one-c", "agent_usage", 3000, `{"agent_session_id":"`+sessionOne+`","message_id":"msg_t-one-c",`+
			`"model":"claude-opus-5-5","input_tokens":1,"output_tokens":1,"cache_creation_input_tokens":10,`+
			`"cache_read_input_tokens":5000,"thinking_tokens":0,"uid":501}`),
	}, host)))
	store, err := mysql.New(db, archive, nil)
	require.NoError(t, err)
	seedSessionRow(t, db, host, sessionOne, "claude-code", "/Users/v/project", 100, 900)
	seedSessionRow(t, db, host, sessionTwo, "claude-code", "/Users/v/other", 200, 800)
	seedSessionOwner(t, store, host, sessionOne, 501)
	seedSessionOwner(t, store, host, sessionTwo, 501)

	t.Run("each session carries its tokens and cache reads apart, and one that sent no usage none", func(t *testing.T) {
		t.Parallel()
		page, err := store.ListAgentSessions(t.Context(), api.AgentSessionFilter{HostID: host}, "", 10)
		require.NoError(t, err)
		tokens, cacheReads := map[string]*int64{}, map[string]*int64{}
		for _, r := range page.Rows {
			tokens[r.AgentSessionID], cacheReads[r.AgentSessionID] = r.Tokens, r.CacheReadTokens
		}
		// Each usage() message is one input and one output token; the third message adds 1 + 1 + 10 written to the cache, and its
		// 5,000 cache-read tokens, most of the session's, are listed apart rather than in the total.
		assert.Equal(t, map[string]*int64{sessionOne: new(int64(16)), sessionTwo: nil}, tokens)
		assert.Equal(t, map[string]*int64{sessionOne: new(int64(5000)), sessionTwo: nil}, cacheReads)
	})

	for name, unreadable := range map[string]visibilityapi.EventArchive{
		"an archive that fails": failingTokens{archive}, "an archive that stalls": stalledTokens{archive},
	} {
		t.Run(name+" leaves the totals out and still lists the sessions", func(t *testing.T) {
			t.Parallel()
			degraded, err := mysql.New(db, unreadable, nil)
			require.NoError(t, err)
			start := time.Now()
			page, err := degraded.ListAgentSessions(t.Context(), api.AgentSessionFilter{HostID: host}, "", 10)
			require.NoError(t, err)
			assert.Less(t, time.Since(start), 10*time.Second, "within the token read's bound, well inside the write timeout")
			require.Len(t, page.Rows, 2)
			for _, r := range page.Rows {
				assert.Nil(t, r.Tokens, r.AgentSessionID)
				assert.Nil(t, r.CacheReadTokens, r.AgentSessionID)
			}
		})
	}
}
