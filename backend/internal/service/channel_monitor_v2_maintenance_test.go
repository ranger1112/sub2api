package service

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2RepairRange(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	parse := func(v string) time.Time { d, err := time.Parse(time.RFC3339, v); require.NoError(t, err); return d }
	start, end, err := ChannelMonitorV2RepairRange(parse("2026-12-08T14:40:00Z"), parse("2026-12-08T16:10:00Z"), now)
	require.NoError(t, err)
	require.Equal(t, parse("2026-12-08T00:00:00Z"), start)
	require.Equal(t, parse("2026-12-09T00:00:00Z"), end)
	for _, pair := range [][2]string{
		{"2026-12-08T00:00:00Z", "2026-12-08T00:00:00Z"},
		{"2026-12-09T00:00:00Z", "2026-12-09T01:00:00Z"},
		{"2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z"},
		{"2026-12-02T14:00:00+08:00", "2026-12-03T00:00:00+08:00"},
	} {
		_, _, err := ChannelMonitorV2RepairRange(parse(pair[0]), parse(pair[1]), now)
		require.Error(t, err, pair)
	}
	start, end, err = ChannelMonitorV2RepairRange(parse("2026-12-07T16:00:00-08:00"), parse("2026-12-09T00:00:00Z"), now)
	require.NoError(t, err)
	require.Equal(t, parse("2026-12-08T00:00:00Z"), start)
	require.Equal(t, parse("2026-12-09T00:00:00Z"), end)
}

type monitorRepairStub struct {
	calls   int
	failAt  int
	execute bool
}

func (s *monitorRepairStub) RepairErrorCategoriesDay(_ context.Context, day, _ time.Time, execute bool) (ChannelMonitorV2RepairDay, error) {
	s.calls++
	s.execute = execute
	if s.calls == s.failAt {
		return ChannelMonitorV2RepairDay{}, errors.New("unavailable source")
	}
	return ChannelMonitorV2RepairDay{Start: day, End: day.Add(24 * time.Hour), Executed: execute}, nil
}

func TestChannelMonitorV2RepairDryRunAndPartialProgress(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	repo := &monitorRepairStub{failAt: 2}
	reports, err := RepairChannelMonitorV2Errors(context.Background(), nil, repo, now.Add(-60*time.Hour), now.Add(-12*time.Hour), now, false)
	require.Error(t, err)
	require.Len(t, reports, 1)
	require.False(t, repo.execute)
}

func TestChannelMonitorV2RepairRejectsBusyAggregatorLock(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT pg_try_advisory_lock($1)")).WithArgs(hashAdvisoryLockID(channelMonitorV2AggregatorLockKey)).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(false))
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	repo := &monitorRepairStub{}
	_, err = RepairChannelMonitorV2Errors(context.Background(), db, repo, now.Add(-24*time.Hour), now.Add(-12*time.Hour), now, true)
	require.ErrorContains(t, err, "lock is busy")
	require.Zero(t, repo.calls)
	require.NoError(t, mock.ExpectationsWereMet())
}
