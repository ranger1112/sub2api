//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"hash/fnv"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2RepairCategoryOnly(t *testing.T) {
	ctx := context.Background()
	schema := fmt.Sprintf("monitor_repair_%d", time.Now().UnixNano())
	_, err := integrationDB.ExecContext(ctx, "CREATE SCHEMA "+schema)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = integrationDB.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE") })
	u, err := url.Parse(integrationDSN)
	require.NoError(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	q.Set("TimeZone", "Asia/Shanghai")
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	db.SetMaxOpenConns(3)
	t.Cleanup(func() { _ = db.Close() })
	tables := []string{"groups", "accounts", "ops_error_logs", "usage_logs", "channel_monitor_v2_watermarks", "channel_monitor_v2_metrics_1m", "channel_monitor_v2_user_metrics_1m", "channel_monitor_v2_latency_histograms_1m", "channel_monitor_v2_error_metrics_1m", "channel_monitor_v2_metrics_rollup", "channel_monitor_v2_user_metrics_rollup", "channel_monitor_v2_latency_histograms_rollup", "channel_monitor_v2_error_metrics_rollup"}
	for _, table := range tables {
		_, err := db.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s (LIKE public.%s INCLUDING ALL)", table, table))
		require.NoError(t, err)
	}
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	end := day.Add(24 * time.Hour)
	now := end.Add(12 * time.Hour)
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO channel_monitor_v2_watermarks(id,usage_coverage_start,error_coverage_start,data_through,backfill_cursor) VALUES (1,$1,$1,$2,$1)`, day.Add(-24*time.Hour), end)
	exec(`INSERT INTO channel_monitor_v2_metrics_1m(bucket_start,platform,model,error_requests,input_tokens) VALUES ($1,'openai','test',0,99),($2,'openai','test',2,123),($3,'openai','test',0,88)`, day.Add(-time.Minute), day.Add(14*time.Hour), end)
	exec(`INSERT INTO channel_monitor_v2_user_metrics_1m(bucket_start,platform,model,user_id,error_requests) VALUES ($1,'openai','test',7,2)`, day.Add(14*time.Hour))
	exec(`INSERT INTO channel_monitor_v2_latency_histograms_1m(bucket_start,platform,model,metric,upper_bound_ms,sample_count) VALUES ($1,'openai','test','duration',100,3)`, day.Add(14*time.Hour))
	exec(`INSERT INTO ops_error_logs(request_id,created_at,platform,model,error_phase,error_type,error_source,status_code,error_message) VALUES
	 ('balance',$1,'openai','test','request','api_error','client_request',429,'rate limit'),
	 ('balance',$1+INTERVAL '1 second','openai','test','request','api_error','client_request',403,'insufficient account balance'),
	 ('context',$1+INTERVAL '2 seconds','openai','test','upstream','upstream_error','upstream',400,'context window exceeded')`, day.Add(14*time.Hour))
	exec(`INSERT INTO channel_monitor_v2_error_metrics_1m(bucket_start,platform,model,error_category,taxonomy_version,error_requests) VALUES ($1,'openai','test','upstream_forbidden',1,1),($1,'openai','test','context_limit',1,1),($2,'openai','outside','other',1,5),($3,'openai','outside','other',1,6)`, day.Add(14*time.Hour), day.Add(-time.Minute), end)
	for _, seconds := range channelMonitorV2FixedRollupSeconds {
		exec(`INSERT INTO channel_monitor_v2_error_metrics_rollup(bucket_start,bucket_seconds,platform,model,error_category,taxonomy_version,error_requests) VALUES ($1,$4,'openai','outside','other',1,5),($2,$4,'openai','test','rate_or_capacity',1,2),($3,$4,'openai','outside','other',1,6)`, day.Add(-24*time.Hour), day.Add(14*time.Hour).Truncate(time.Duration(seconds)*time.Second), end, seconds)
		exec(`INSERT INTO channel_monitor_v2_metrics_rollup(bucket_start,bucket_seconds,platform,model,input_tokens) VALUES ($1,$2,'openai','test',456)`, day, seconds)
		exec(`INSERT INTO channel_monitor_v2_user_metrics_rollup(bucket_start,bucket_seconds,platform,model,user_id,input_tokens) VALUES ($1,$2,'openai','test',7,456)`, day, seconds)
		exec(`INSERT INTO channel_monitor_v2_latency_histograms_rollup(bucket_start,bucket_seconds,platform,model,metric,upper_bound_ms,sample_count) VALUES ($1,$2,'openai','test','duration',100,3)`, day, seconds)
	}
	snapshot := func(table string) string {
		t.Helper()
		var result string
		err := db.QueryRowContext(ctx, "SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb)::text FROM "+table+" t").Scan(&result)
		require.NoError(t, err)
		return result
	}
	untouched := map[string]string{}
	for _, table := range tables {
		if !strings.Contains(table, "error_metrics") {
			untouched[table] = snapshot(table)
		}
	}
	repo := NewChannelMonitorV2RepairRepository(db)
	// Hold the exact lock used by the live aggregator on another pinned session.
	lockConn, err := db.Conn(ctx)
	require.NoError(t, err)
	hash := fnv.New64a()
	_, err = hash.Write([]byte("channel-monitor-v2-aggregator"))
	require.NoError(t, err)
	lockID := int64(hash.Sum64())
	_, err = lockConn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", lockID)
	require.NoError(t, err)
	_, err = service.RepairChannelMonitorV2Errors(ctx, db, repo, day, end, now, true)
	require.ErrorContains(t, err, "lock is busy")
	_, err = lockConn.ExecContext(ctx, "SELECT pg_advisory_unlock($1)", lockID)
	require.NoError(t, err)
	require.NoError(t, lockConn.Close())
	minuteBefore, rollupBefore := snapshot("channel_monitor_v2_error_metrics_1m"), snapshot("channel_monitor_v2_error_metrics_rollup")
	report, err := repo.RepairErrorCategoriesDay(ctx, day, now, false)
	require.NoError(t, err)
	require.EqualValues(t, 2, report.Matched)
	require.EqualValues(t, 1, report.Reclassified)
	require.Equal(t, map[string]int64{"quota_or_balance": 1, "context_limit": 1}, report.After)
	require.Equal(t, minuteBefore, snapshot("channel_monitor_v2_error_metrics_1m"))
	require.Equal(t, rollupBefore, snapshot("channel_monitor_v2_error_metrics_rollup"))

	// A failed final-tier insert must roll back every earlier delete/insert.
	exec(`CREATE FUNCTION reject_daily() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.bucket_seconds = 86400 THEN RAISE EXCEPTION 'injected daily failure'; END IF; RETURN NEW; END $$`)
	exec(`CREATE TRIGGER reject_daily BEFORE INSERT ON channel_monitor_v2_error_metrics_rollup FOR EACH ROW EXECUTE FUNCTION reject_daily()`)
	_, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.ErrorContains(t, err, "injected daily failure")
	require.Equal(t, minuteBefore, snapshot("channel_monitor_v2_error_metrics_1m"))
	require.Equal(t, rollupBefore, snapshot("channel_monitor_v2_error_metrics_rollup"))
	exec(`DROP TRIGGER reject_daily ON channel_monitor_v2_error_metrics_rollup`)

	reports, err := service.RepairChannelMonitorV2Errors(ctx, db, repo, day.Add(14*time.Hour+40*time.Minute), day.Add(16*time.Hour+10*time.Minute), now, true)
	require.NoError(t, err)
	require.Len(t, reports, 1)
	require.True(t, reports[0].Executed)
	for _, table := range tables {
		if original, ok := untouched[table]; ok {
			require.Equal(t, original, snapshot(table), table)
		}
	}
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_error_metrics_rollup WHERE bucket_start >= $1 AND bucket_start < $2 AND taxonomy_version=$3`, day, end, service.ChannelMonitorV2TaxonomyVersion).Scan(&count))
	require.Equal(t, 8, count) // two categories in each of four fixed tiers
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_error_metrics_rollup WHERE (bucket_start < $1 OR bucket_start >= $2) AND taxonomy_version=1`, day, end).Scan(&count))
	require.Equal(t, 8, count)
	minuteAfter, rollupAfter := snapshot("channel_monitor_v2_error_metrics_1m"), snapshot("channel_monitor_v2_error_metrics_rollup")
	report, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.NoError(t, err)
	require.Zero(t, report.Reclassified)
	require.Equal(t, minuteAfter, snapshot("channel_monitor_v2_error_metrics_1m"))
	require.Equal(t, rollupAfter, snapshot("channel_monitor_v2_error_metrics_rollup"))

	// Unknown versions and mixed versions within one minute key fail closed.
	exec(`UPDATE channel_monitor_v2_error_metrics_1m SET taxonomy_version=$3 WHERE bucket_start >= $1 AND bucket_start < $2`, day, end, service.ChannelMonitorV2TaxonomyVersion+1)
	_, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.ErrorContains(t, err, "disagree")
	exec(`UPDATE channel_monitor_v2_error_metrics_1m SET taxonomy_version=$3 WHERE bucket_start >= $1 AND bucket_start < $2`, day, end, service.ChannelMonitorV2TaxonomyVersion)
	exec(`UPDATE channel_monitor_v2_error_metrics_1m SET taxonomy_version=1 WHERE bucket_start >= $1 AND bucket_start < $2 AND error_category='context_limit'`, day, end)
	_, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.ErrorContains(t, err, "disagree")
	exec(`UPDATE channel_monitor_v2_error_metrics_1m SET taxonomy_version=$3 WHERE bucket_start >= $1 AND bucket_start < $2`, day, end, service.ChannelMonitorV2TaxonomyVersion)

	// Retained aggregate counts prove missing source rows; never overwrite them.
	exec(`DELETE FROM ops_error_logs WHERE request_id='context'`)
	_, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.ErrorContains(t, err, "disagree")
	require.Equal(t, minuteAfter, snapshot("channel_monitor_v2_error_metrics_1m"))
	require.Equal(t, rollupAfter, snapshot("channel_monitor_v2_error_metrics_rollup"))
	exec(`UPDATE channel_monitor_v2_watermarks SET error_coverage_start=NULL`)
	_, err = repo.RepairErrorCategoriesDay(ctx, day, now, false)
	require.ErrorContains(t, err, "coverage")

	// With completed watermarks and retained surrounding zero-count minute
	// facts, an actually empty raw day is safe (no raw MIN timestamp needed).
	exec(`DELETE FROM ops_error_logs`)
	exec(`DELETE FROM channel_monitor_v2_error_metrics_1m`)
	exec(`UPDATE channel_monitor_v2_metrics_1m SET error_requests=0`)
	exec(`UPDATE channel_monitor_v2_watermarks SET error_coverage_start=$1`, day)
	missingSourceMinute, missingSourceRollup := snapshot("channel_monitor_v2_error_metrics_1m"), snapshot("channel_monitor_v2_error_metrics_rollup")
	_, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.ErrorContains(t, err, "rollup totals disagree")
	require.Equal(t, missingSourceMinute, snapshot("channel_monitor_v2_error_metrics_1m"))
	require.Equal(t, missingSourceRollup, snapshot("channel_monitor_v2_error_metrics_rollup"))
	exec(`DELETE FROM channel_monitor_v2_error_metrics_rollup`)
	report, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.NoError(t, err)
	require.Zero(t, report.Matched)
	require.Empty(t, report.After)

	// Disjoint v1/v2/v3 minute contributions may share a parent rollup bucket.
	// They are not duplicate versions of a minute and must remain repairable.
	exec(`INSERT INTO ops_error_logs(request_id,created_at,platform,model,error_phase,error_type,status_code,error_message) VALUES
	 ('mixed-one',$1,'openai','mixed','upstream','upstream_error',401,'invalid api key'),
	 ('mixed-two',$1+INTERVAL '1 minute','openai','mixed','upstream','upstream_error',401,'invalid api key'),
	 ('mixed-three',$1+INTERVAL '2 minutes','openai','mixed','upstream','upstream_error',401,'invalid api key')`, day.Add(time.Hour))
	exec(`INSERT INTO channel_monitor_v2_metrics_1m(bucket_start,platform,model,error_requests) VALUES ($1,'openai','mixed',1),($1+INTERVAL '1 minute','openai','mixed',1),($1+INTERVAL '2 minutes','openai','mixed',1)`, day.Add(time.Hour))
	exec(`INSERT INTO channel_monitor_v2_error_metrics_1m(bucket_start,platform,model,error_category,taxonomy_version,error_requests) VALUES ($1,'openai','mixed','authentication',1,1),($1+INTERVAL '1 minute','openai','mixed','authentication',2,1),($1+INTERVAL '2 minutes','openai','mixed','authentication',$2,1)`, day.Add(time.Hour), service.ChannelMonitorV2TaxonomyVersion)
	for _, seconds := range channelMonitorV2FixedRollupSeconds {
		exec(channelMonitorV2ErrorRollupSQL, fmt.Sprintf("%d seconds", seconds), seconds, day, end)
	}
	report, err = repo.RepairErrorCategoriesDay(ctx, day, now, true)
	require.NoError(t, err)
	require.EqualValues(t, 3, report.Matched)
	require.Zero(t, report.Reclassified)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channel_monitor_v2_error_metrics_rollup WHERE taxonomy_version=1`).Scan(&count))
	require.Zero(t, count)
}
