package repository

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2RepairRejectsMissingCoverageReadOnly(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	day := time.Now().UTC().Truncate(24 * time.Hour).Add(-24 * time.Hour)
	mock.ExpectBegin()
	for _, setting := range []string{"SET LOCAL TIME ZONE 'UTC'", "SET LOCAL statement_timeout = '120s'", "SET LOCAL lock_timeout = '5s'"} {
		mock.ExpectExec(regexp.QuoteMeta(setting)).WillReturnResult(sqlmock.NewResult(0, 0))
	}
	mock.ExpectQuery("SELECT COALESCE").WithArgs(day, day.Add(24*time.Hour)).WillReturnRows(sqlmock.NewRows([]string{"covered"}).AddRow(false))
	mock.ExpectRollback()
	_, err = NewChannelMonitorV2RepairRepository(db).RepairErrorCategoriesDay(context.Background(), day, day.Add(36*time.Hour), false)
	require.ErrorContains(t, err, "coverage")
	require.NoError(t, mock.ExpectationsWereMet())
}
