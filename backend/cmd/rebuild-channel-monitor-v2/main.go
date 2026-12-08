package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	_ "github.com/lib/pq"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		// Database errors can include connection credentials or raw error values.
		// Print only the maintenance error from run, never a DSN or row payload.
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("rebuild-channel-monitor-v2", flag.ContinueOnError)
	flags.SetOutput(output)
	fromRaw := flags.String("from", "", "required RFC3339 inclusive start; expanded to full UTC day")
	toRaw := flags.String("to", "", "required RFC3339 exclusive end; expanded to full UTC day")
	execute := flags.Bool("execute", false, "replace error category aggregates only (default: read-only dry-run)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments")
	}
	from, err := time.Parse(time.RFC3339, *fromRaw)
	if err != nil {
		return fmt.Errorf("--from must be an explicit RFC3339 timestamp")
	}
	to, err := time.Parse(time.RFC3339, *toRaw)
	if err != nil {
		return fmt.Errorf("--to must be an explicit RFC3339 timestamp")
	}
	now := time.Now().UTC()
	start, end, err := service.ChannelMonitorV2RepairRange(from, to, now)
	if err != nil {
		return err
	}
	mode := "dry-run"
	if *execute {
		mode = "execute"
	}
	fmt.Fprintf(output, "mode=%s taxonomy_version=%d from=%s to=%s (whole UTC days)\n", mode, service.ChannelMonitorV2TaxonomyVersion, start.Format(time.RFC3339), end.Format(time.RFC3339))
	cfg, err := config.LoadForBootstrap()
	if err != nil {
		return fmt.Errorf("could not load database configuration")
	}
	// Never use InitEnt here: maintenance must not auto-apply migrations.
	db, err := sql.Open("postgres", cfg.Database.DSN())
	if err != nil {
		return fmt.Errorf("could not open database")
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(2) // pinned advisory lock plus one day transaction
	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("could not connect to database")
	}
	reports, repairErr := service.RepairChannelMonitorV2Errors(ctx, db, repository.NewChannelMonitorV2RepairRepository(db), from, to, now, *execute)
	for _, report := range reports {
		if err := json.NewEncoder(output).Encode(report); err != nil {
			return fmt.Errorf("could not write repair report")
		}
	}
	if repairErr != nil {
		// SQL errors may echo a raw error row, so details stay out of CLI output.
		return fmt.Errorf("repair failed; completed days are reported above; check coverage, raw/category totals, and aggregator lock before retrying")
	}
	fmt.Fprintln(output, "Only the reported days' error categories were considered; earlier taxonomy-v1 history remains unchanged.")
	return nil
}
