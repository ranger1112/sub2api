//go:build integration

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2TaxonomyPostgresParity(t *testing.T) {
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
	// Session-local fixtures shadow real tables; closing the session removes all of them.
	exec(`CREATE TEMP TABLE groups (id bigint, platform text);
	CREATE TEMP TABLE accounts (id bigint, platform text);
	CREATE TEMP TABLE ops_error_logs (
	 id bigint, request_id text, created_at timestamptz, platform text, group_id bigint, account_id bigint,
	 requested_model text, model text, user_id bigint, error_type text, error_owner text, error_source text,
	 status_code int, upstream_status_code int, error_message text, upstream_error_message text,
	 upstream_error_detail text, error_body text, upstream_errors jsonb, is_count_tokens boolean DEFAULT false);
	CREATE TEMP TABLE channel_monitor_v2_error_metrics_1m (
	 bucket_start timestamptz, platform text, group_id bigint, model text, error_category text,
	 taxonomy_version int, error_requests bigint,
	 PRIMARY KEY(bucket_start,platform,group_id,model,error_category,taxonomy_version));
	CREATE TEMP TABLE channel_monitor_v2_error_metrics_rollup (
	 bucket_start timestamptz, bucket_seconds int, platform text, group_id bigint, model text,
	 error_category text, taxonomy_version int, error_requests bigint)`)
	start := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	cases := []struct {
		input                                         service.ChannelMonitorV2ErrorInput
		upstreamJSON, upstreamMessage, upstreamDetail string
		want                                          string
	}{
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: "Insufficient account balance"}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: " CLIENT_REQUEST ", StatusCode: 403, Message: "INSUFFICIENT_BALANCE"}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: strings.Repeat("a", 650) + " Insufficient account balance"}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "upstream_http", ErrorOwner: "provider", StatusCode: 403, Message: "Insufficient account balance"}, want: "upstream_forbidden"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, UpstreamStatusCode: 403, Message: "INSUFFICIENT_BALANCE"}, want: "upstream_forbidden"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: "INSUFFICIENT_BALANCE", HasUpstreamEvidence: true}, upstreamJSON: `[{}]`, want: "upstream_forbidden"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: "INSUFFICIENT_BALANCE", HasUpstreamEvidence: true}, upstreamMessage: "provider rejected", want: "upstream_forbidden"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: "INSUFFICIENT_BALANCE", HasUpstreamEvidence: true}, upstreamDetail: "provider rejected", want: "upstream_forbidden"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: "INSUFFICIENTXBALANCE"}, want: "upstream_forbidden"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 502, Message: "bad gateway"}, want: "upstream_5xx"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 502, Message: "http2 connection reset"}, want: "transport_or_stream"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 403, Message: "insufficient quota"}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: `{"error":{"type":"rate_limit_error","code":"API_KEY_QUOTA_EXHAUSTED"}}`}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: `{"error":{"type":"insufficient_quota"}}`}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: `{"error":{"code":429,"message":"API key 额度已用完","status":"RESOURCE_EXHAUSTED"}}`}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, HasUpstreamEvidence: true, Message: "API_KEY_QUOTA_EXHAUSTED"}, upstreamJSON: `[{}]`, want: "rate_or_capacity"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "upstream_http", ErrorOwner: "provider", StatusCode: 429, Message: "insufficient_quota"}, want: "rate_or_capacity"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: "concurrency limit"}, want: "rate_or_capacity"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorType: "invalid_request_error", StatusCode: 400, Message: `{"error":{"code":"model_not_found","message":"unavailable on account"}}`}, want: "model_unsupported"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 404, Message: "ModelNotFound"}, want: "model_unsupported"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "UnknownModel"}, want: "model_unsupported"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "unknown provider for model"}, want: "model_unsupported"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "model is not supported when using Codex"}, want: "model_unsupported"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorType: "invalid_request_error", StatusCode: 400, Message: "missing required parameter"}, want: "invalid_request"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 404, Message: "endpoint not found"}, want: "not_found"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 502, Message: "previous model_not_found"}, want: "upstream_5xx"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 502, Message: "invalid_request_error: model_not_found"}, want: "invalid_request"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 401, Message: "http2 stream error"}, want: "authentication"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 502, ErrorOwner: "provider", Message: "subscription error"}, want: "quota_or_balance"},
		{input: service.ChannelMonitorV2ErrorInput{ErrorType: "model_not_found", StatusCode: 404, Message: "no available OpenAI accounts supporting model: missing"}, want: "model_unsupported"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 503, Message: "no available OpenAI accounts supporting model: existing"}, want: "internal"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 400, UpstreamStatusCode: 502, Message: "model_not_found"}, want: "upstream_5xx"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "http2 stream error; model_not_found"}, want: "transport_or_stream"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "deadline exceeded; model_not_found"}, want: "timeout"},
		{input: service.ChannelMonitorV2ErrorInput{StatusCode: 503, Message: "no available accounts"}, want: "account_pool_unavailable"},
	}
	for i, tc := range cases {
		upstreamJSON := tc.upstreamJSON
		if upstreamJSON == "" {
			upstreamJSON = "[]"
		}
		require.Equal(t, tc.want, service.ClassifyChannelMonitorV2Error(tc.input))
		exec(`INSERT INTO ops_error_logs(id,request_id,created_at,platform,model,error_type,error_owner,error_source,status_code,upstream_status_code,error_message,upstream_errors,upstream_error_message,upstream_error_detail)
		 VALUES ($1,$2,$3,'openai',$2,$4,$5,$6,$7,$8,$9,$10::jsonb,$11,$12)`, i+1, fmt.Sprint(i), start, tc.input.ErrorType, tc.input.ErrorOwner, tc.input.ErrorSource, tc.input.StatusCode, tc.input.UpstreamStatusCode, tc.input.Message, upstreamJSON, tc.upstreamMessage, tc.upstreamDetail)
	}
	exec(channelMonitorV2ErrorCategoriesSQL, start, start.Add(time.Minute))
	for i, tc := range cases {
		var category string
		var version, count int
		err := db.QueryRowContext(ctx, `SELECT error_category,taxonomy_version,error_requests FROM channel_monitor_v2_error_metrics_1m WHERE model=$1`, fmt.Sprint(i)).Scan(&category, &version, &count)
		require.NoError(t, err)
		require.Equal(t, tc.want, category, "case %d", i)
		require.Equal(t, service.ChannelMonitorV2TaxonomyVersion, version)
		require.Equal(t, 1, count)
	}
	// A coarse bucket legitimately includes disjoint minutes from all supported taxonomies.
	exec(`INSERT INTO channel_monitor_v2_error_metrics_rollup VALUES ($1,300,'openai',0,'mixed','quota_or_balance',1,7),($1,300,'openai',0,'mixed','quota_or_balance',2,11),($1,300,'openai',0,'mixed','quota_or_balance',3,13),($1,300,'openai',0,'mixed','quota_or_balance',$2,100)`, start, service.ChannelMonitorV2TaxonomyVersion+1)
	repo := &channelMonitorV2Repository{db: db}
	filter := service.ChannelMonitorV2Filter{Start: start, End: start.Add(5 * time.Minute), Bucket: 5 * time.Minute}
	cfg := service.ChannelMonitorV2Config{Platforms: []service.ChannelMonitorV2PlatformConfig{{Platform: "openai", Enabled: true}}, IgnoredErrorCategories: []string{"quota_or_balance"}}
	for i, tc := range cases {
		details, err := repo.loadErrorDetails(ctx, service.ChannelMonitorV2Filter{Start: start, End: start.Add(time.Minute), Models: []string{fmt.Sprint(i)}}, cfg)
		require.NoError(t, err)
		require.Condition(t, func() bool {
			for _, detail := range details[tc.want] {
				if detail.Model == fmt.Sprint(i) {
					return true
				}
			}
			return false
		}, "drilldown category mismatch for case %d", i)
	}
	_, total, err := repo.loadIgnoredErrorCounts(ctx, filter, cfg)
	require.NoError(t, err)
	require.EqualValues(t, 31, total)
	byModel, total, err := repo.loadIgnoredErrorCountsByPlatformModel(ctx, filter, cfg)
	require.NoError(t, err)
	require.EqualValues(t, 31, total)
	require.EqualValues(t, 31, byModel["openai\x00mixed"])
	_, byDimension, err := repo.loadIgnoredErrorCountsByMatrixKey(ctx, filter, cfg, service.ChannelMonitorV2GroupByPlatform)
	require.NoError(t, err)
	require.EqualValues(t, 31, byDimension[channelMonitorV2MatrixKey{platform: "openai"}])
}
