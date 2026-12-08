//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2ViewsShareScoring(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("postgres", integrationDSN)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, query, args...)
		require.NoError(t, err)
	}
	for _, table := range []string{"groups", "channel_monitor_v2_watermarks", "channel_monitor_v2_metrics_rollup", "channel_monitor_v2_latency_histograms_rollup", "channel_monitor_v2_error_metrics_rollup"} {
		exec(fmt.Sprintf("CREATE TEMP TABLE %s (LIKE public.%s INCLUDING ALL)", table, table))
	}
	start := time.Now().UTC().Truncate(5 * time.Minute).Add(-10 * time.Minute)
	end := start.Add(5 * time.Minute)
	exec(`INSERT INTO channel_monitor_v2_watermarks (id,usage_coverage_start,error_coverage_start,data_through,last_successful_at,backfill_cursor) VALUES (1,$1,$1,$2,$2,$1)`, start, end)
	cfg := service.ChannelMonitorV2Config{
		Platforms:              []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true, Models: []string{"test"}}},
		IgnoredErrorCategories: []string{"quota_or_balance"},
		HealthThresholds:       service.DefaultChannelMonitorV2HealthThresholds(),
	}
	filter := service.ChannelMonitorV2Filter{Start: start, End: end, Bucket: 5 * time.Minute}
	repo := &channelMonitorV2Repository{db: db}
	for _, tc := range []struct {
		name                                string
		success, errors, ignored, ttftCount int64
		wantSample, wantTTFT                string
	}{
		{"sampled", 80, 20, 10, 80, "sufficient", "sufficient"},
		{"low effective sample", 3, 97, 97, 3, "insufficient_sample", "insufficient_sample"},
		{"all ignored", 0, 100, 100, 0, "insufficient_sample", "no_data"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec(`DELETE FROM channel_monitor_v2_metrics_rollup; DELETE FROM channel_monitor_v2_error_metrics_rollup; DELETE FROM channel_monitor_v2_latency_histograms_rollup`)
			exec(`INSERT INTO channel_monitor_v2_metrics_rollup (bucket_start,bucket_seconds,platform,model,success_requests,error_requests,ttft_sum_ms,ttft_count,input_tokens,cache_read_tokens) VALUES ($1,300,'openai','test',$2,$3,4000*$4,$4,0,0)`, start, tc.success, tc.errors, tc.ttftCount)
			exec(`INSERT INTO channel_monitor_v2_error_metrics_rollup (bucket_start,bucket_seconds,platform,model,error_category,taxonomy_version,error_requests) VALUES ($1,300,'openai','test','quota_or_balance',1,$2)`, start, tc.ignored)
			if tc.ttftCount > 0 {
				exec(`INSERT INTO channel_monitor_v2_latency_histograms_rollup (bucket_start,bucket_seconds,platform,model,metric,upper_bound_ms,sample_count) VALUES ($1,300,'openai','test','ttft',4000,$2)`, start, tc.ttftCount)
			}
			snapshot, err := repo.GetSnapshot(ctx, filter, cfg, false)
			require.NoError(t, err)
			models, err := repo.GetModels(ctx, filter, cfg, false)
			require.NoError(t, err)
			matrix, err := repo.GetMatrix(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatformModel, false)
			require.NoError(t, err)
			require.Len(t, models.Items, 1)
			require.Len(t, matrix.Items, 1)
			require.Len(t, matrix.Items[0].Buckets, 1)
			require.Len(t, snapshot.Trend, 1)
			for _, h := range []service.ChannelMonitorV2Health{models.Items[0].Health, matrix.Items[0].Health, matrix.Items[0].Buckets[0].Health, snapshot.Trend[0].Health} {
				require.Equal(t, snapshot.Health, h)
			}
			require.Equal(t, tc.wantSample, snapshot.Health.SampleStatus)
			require.Equal(t, tc.wantTTFT, snapshot.Health.TTFTSampleStatus)
			require.Equal(t, "not_applicable", snapshot.Health.CacheSampleStatus)
			require.Equal(t, tc.success+tc.errors-tc.ignored, *snapshot.Metrics.ScoringRequestCount)
			require.Equal(t, tc.success+tc.errors, snapshot.Metrics.RequestCount)
			if tc.wantSample == "sufficient" {
				require.InDelta(t, 10.0/90.0, snapshot.Metrics.ErrorRate, .00001)
				require.InDelta(t, .8, snapshot.Metrics.SuccessRate, .00001)
			} else {
				require.Nil(t, snapshot.Health.Score)
				require.Equal(t, "unknown", snapshot.Health.Overall)
			}
		})
	}
}
