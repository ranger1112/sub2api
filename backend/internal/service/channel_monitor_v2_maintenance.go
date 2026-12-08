package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const ChannelMonitorV2RepairMaxDays = 7

// ChannelMonitorV2RepairRange expands a half-open user interval to complete UTC
// days. Only closed days within surviving minute-fact retention are eligible.
func ChannelMonitorV2RepairRange(from, to, now time.Time) (time.Time, time.Time, error) {
	if from.IsZero() || to.IsZero() || !from.Before(to) {
		return time.Time{}, time.Time{}, errors.New("from and to must define a nonempty interval")
	}
	from, to, now = from.UTC(), to.UTC(), now.UTC()
	start := from.Truncate(24 * time.Hour)
	end := to.Truncate(24 * time.Hour)
	if !to.Equal(end) {
		end = end.Add(24 * time.Hour)
	}
	if end.After(now.Truncate(24 * time.Hour)) {
		return time.Time{}, time.Time{}, errors.New("repair includes a future or incomplete UTC day")
	}
	if end.Sub(start) > ChannelMonitorV2RepairMaxDays*24*time.Hour || start.Before(now.Truncate(time.Minute).Add(-ChannelMonitorV2RepairMaxDays*24*time.Hour)) {
		return time.Time{}, time.Time{}, errors.New("repair exceeds surviving seven-day minute verification coverage")
	}
	return start, end, nil
}

type ChannelMonitorV2RepairDay struct {
	Start        time.Time        `json:"start"`
	End          time.Time        `json:"end"`
	Matched      int64            `json:"matched"`
	Reclassified int64            `json:"reclassified"`
	Before       map[string]int64 `json:"before"`
	After        map[string]int64 `json:"after"`
	Executed     bool             `json:"executed"`
}

type ChannelMonitorV2RepairRepository interface {
	RepairErrorCategoriesDay(context.Context, time.Time, time.Time, bool) (ChannelMonitorV2RepairDay, error)
}

// RepairChannelMonitorV2Errors deliberately does not use RecomputeRange: that
// operation rewrites usage, users, histograms, retention, and watermarks too.
func RepairChannelMonitorV2Errors(ctx context.Context, db *sql.DB, repo ChannelMonitorV2RepairRepository, from, to, now time.Time, execute bool) ([]ChannelMonitorV2RepairDay, error) {
	start, end, err := ChannelMonitorV2RepairRange(from, to, now)
	if err != nil {
		return nil, err
	}
	if repo == nil {
		return nil, errors.New("repair repository is required")
	}
	if execute {
		if db == nil {
			return nil, errors.New("database is required for repair lock")
		}
		release, acquired, err := tryAcquireDBAdvisoryLockWithError(ctx, db, hashAdvisoryLockID(channelMonitorV2AggregatorLockKey))
		if err != nil {
			return nil, err
		}
		if !acquired {
			return nil, errors.New("channel monitor aggregator lock is busy; retry later")
		}
		defer release()
	}
	var reports []ChannelMonitorV2RepairDay
	for day := start; day.Before(end); day = day.Add(24 * time.Hour) {
		report, err := repo.RepairErrorCategoriesDay(ctx, day, now, execute)
		if err != nil {
			return reports, fmt.Errorf("repair UTC day %s: %w", day.Format("2006-01-02"), err)
		}
		reports = append(reports, report)
	}
	return reports, nil
}
