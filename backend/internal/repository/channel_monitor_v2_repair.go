package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// NewChannelMonitorV2RepairRepository exposes only category maintenance, not the
// full recompute operation (which would also rewrite billing-independent facts).
func NewChannelMonitorV2RepairRepository(db *sql.DB) service.ChannelMonitorV2RepairRepository {
	return &channelMonitorV2Repository{db: db}
}

func (r *channelMonitorV2Repository) RepairErrorCategoriesDay(ctx context.Context, start, now time.Time, execute bool) (service.ChannelMonitorV2RepairDay, error) {
	end := start.Add(24 * time.Hour)
	report := service.ChannelMonitorV2RepairDay{Start: start, End: end, Before: map[string]int64{}, After: map[string]int64{}}
	if r == nil || r.db == nil {
		return report, errors.New("repair database is required")
	}
	validatedStart, validatedEnd, err := service.ChannelMonitorV2RepairRange(start, end, now)
	if err != nil {
		return report, err
	}
	if !start.Equal(validatedStart) || !end.Equal(validatedEnd) {
		return report, errors.New("repair must cover exactly one UTC day")
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: !execute})
	if err != nil {
		return report, err
	}
	defer func() { _ = tx.Rollback() }()
	for _, setting := range []string{"SET LOCAL TIME ZONE 'UTC'", "SET LOCAL statement_timeout = '120s'", "SET LOCAL lock_timeout = '5s'"} {
		if _, err := tx.ExecContext(ctx, setting); err != nil {
			return report, err
		}
	}
	var covered bool
	// Completed watermarks and retained surrounding minute bounds are conservative
	// eligibility preconditions, not proof that every raw row survives. Exact
	// minute and rollup reconciliation below rejects conflicting evidence.
	// Never infer coverage from the earliest raw error (empty days are legitimate).
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((
	 SELECT error_coverage_start <= $1 AND usage_coverage_start <= $1 AND data_through >= $2
	 FROM channel_monitor_v2_watermarks WHERE id = 1), FALSE)
	 AND EXISTS (SELECT 1 FROM channel_monitor_v2_metrics_1m WHERE bucket_start <= $1)
	 AND EXISTS (SELECT 1 FROM channel_monitor_v2_metrics_1m WHERE bucket_start >= $2 - INTERVAL '1 minute')`, start, end).Scan(&covered); err != nil {
		return report, err
	}
	if !covered {
		return report, errors.New("missing completed watermark or retained minute verification coverage")
	}
	var mismatched int64
	if err := tx.QueryRowContext(ctx, channelMonitorV2RepairVerifySQL, start, end).Scan(&mismatched); err != nil {
		return report, fmt.Errorf("verify raw error coverage: %w", err)
	}
	if mismatched != 0 {
		return report, fmt.Errorf("raw errors, minute error_requests, and category totals disagree in %d keys; refusing repair", mismatched)
	}
	// Surviving coarse totals are an additional witness for empty days: if all
	// raw/minute rows disappeared together, do not erase nonempty history.
	for _, seconds := range channelMonitorV2FixedRollupSeconds {
		if err := tx.QueryRowContext(ctx, channelMonitorV2RepairRollupVerifySQL, fmt.Sprintf("%d seconds", seconds), seconds, start, end).Scan(&mismatched); err != nil {
			return report, err
		}
		if mismatched != 0 {
			return report, fmt.Errorf("minute and %ds category rollup totals disagree; refusing repair", seconds)
		}
	}
	if report.Before, err = channelMonitorV2RepairCounts(ctx, tx, `SELECT error_category, SUM(error_requests) FROM channel_monitor_v2_error_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2 GROUP BY 1`, start, end); err != nil {
		return report, err
	}
	if report.After, err = channelMonitorV2RepairCounts(ctx, tx, channelMonitorV2ClassifiedErrorsSQL+` SELECT category, COUNT(*) FROM classified GROUP BY 1`, start, end); err != nil {
		return report, err
	}
	for _, count := range report.After {
		report.Matched += count
	}
	// This is the number moved between per-minute category histogram cells,
	// not a claim to identify individual requests in aggregated historical data.
	if err := tx.QueryRowContext(ctx, channelMonitorV2ClassifiedErrorsSQL+`,
	 expected AS (SELECT bucket_start, platform, group_id, model, category AS error_category, COUNT(*) AS n FROM classified GROUP BY 1,2,3,4,5),
	 old AS (SELECT bucket_start, platform, group_id, model, error_category, SUM(error_requests) AS n FROM channel_monitor_v2_error_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2 GROUP BY 1,2,3,4,5)
	 SELECT COALESCE(SUM(GREATEST(expected.n - COALESCE(old.n, 0), 0)), 0) FROM expected LEFT JOIN old USING (bucket_start, platform, group_id, model, error_category)`, start, end).Scan(&report.Reclassified); err != nil {
		return report, err
	}
	if execute {
		if _, err := tx.ExecContext(ctx, `DELETE FROM channel_monitor_v2_error_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2`, start, end); err != nil {
			return report, err
		}
		if _, err := tx.ExecContext(ctx, channelMonitorV2ErrorCategoriesSQL, start, end); err != nil {
			return report, fmt.Errorf("replace error categories: %w", err)
		}
		// Full UTC days align every fixed tier. Never call the normal rollup
		// helper: its same-bucket optimization skips 12h/1d and rewrites other tables.
		for _, seconds := range channelMonitorV2FixedRollupSeconds {
			interval := fmt.Sprintf("%d seconds", seconds)
			if _, err := tx.ExecContext(ctx, fmt.Sprintf(channelMonitorV2FixedRollupDeleteSQL, "channel_monitor_v2_error_metrics_rollup"), interval, seconds, start, end); err != nil {
				return report, err
			}
			if _, err := tx.ExecContext(ctx, channelMonitorV2ErrorRollupSQL, interval, seconds, start, end); err != nil {
				return report, err
			}
		}
		if err := tx.QueryRowContext(ctx, channelMonitorV2RepairVerifySQL, start, end).Scan(&mismatched); err != nil {
			return report, err
		}
		if mismatched != 0 {
			return report, errors.New("post-repair category totals disagree; transaction rolled back")
		}
	}
	if err := tx.Commit(); err != nil {
		return report, err
	}
	report.Executed = execute
	return report, nil
}

func channelMonitorV2RepairCounts(ctx context.Context, tx *sql.Tx, query string, start, end time.Time) (map[string]int64, error) {
	rows, err := tx.QueryContext(ctx, query, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	counts := map[string]int64{}
	for rows.Next() {
		var category string
		var count int64
		if err := rows.Scan(&category, &count); err != nil {
			return nil, err
		}
		counts[category] = count
	}
	return counts, rows.Err()
}

const channelMonitorV2RepairRollupVerifySQL = `
 WITH minutes AS (
 SELECT date_bin($1::interval, bucket_start, ` + channelMonitorV2DateBinOrigin + `) AS bucket_start, platform, group_id, model, SUM(error_requests) AS n
 FROM channel_monitor_v2_error_metrics_1m WHERE bucket_start >= $3 AND bucket_start < $4 GROUP BY 1,2,3,4
 ), rollups AS (
 SELECT bucket_start, platform, group_id, model, SUM(error_requests) AS n
 FROM channel_monitor_v2_error_metrics_rollup WHERE bucket_seconds = $2 AND bucket_start >= $3 AND bucket_start < $4 GROUP BY 1,2,3,4
 )
 SELECT COUNT(*) FROM minutes FULL JOIN rollups USING(bucket_start,platform,group_id,model)
 WHERE COALESCE(minutes.n,0) <> COALESCE(rollups.n,0)`

var channelMonitorV2RepairVerifySQL = channelMonitorV2ClassifiedErrorsSQL + `,
 raw AS (SELECT bucket_start, platform, group_id, model, COUNT(*) AS n FROM classified GROUP BY 1,2,3,4),
 metrics AS (SELECT bucket_start, platform, group_id, model, error_requests AS n FROM channel_monitor_v2_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2),
 categories AS (SELECT bucket_start, platform, group_id, model, SUM(error_requests) AS n, (BOOL_AND(taxonomy_version BETWEEN ` + fmt.Sprint(service.ChannelMonitorV2MinTaxonomyVersion) + ` AND ` + fmt.Sprint(service.ChannelMonitorV2TaxonomyVersion) + `) AND COUNT(DISTINCT taxonomy_version) = 1) AS known FROM channel_monitor_v2_error_metrics_1m WHERE bucket_start >= $1 AND bucket_start < $2 GROUP BY 1,2,3,4)
 SELECT COUNT(*) FROM raw FULL JOIN metrics USING (bucket_start, platform, group_id, model)
 FULL JOIN categories USING (bucket_start, platform, group_id, model)
 WHERE COALESCE(raw.n,0) <> COALESCE(metrics.n,0) OR COALESCE(raw.n,0) <> COALESCE(categories.n,0) OR categories.known IS FALSE`
