package main

import (
	"bytes"
	"context"
	"testing"
)

func TestHelpReturnsBeforeConfigurationOrDatabase(t *testing.T) {
	// Invalid configuration and an already-cancelled context must not matter
	// when help short-circuits before configuration loading or database access.
	t.Setenv("DATABASE_PORT", "not-a-port")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, arg := range []string{"--help", "-h"} {
		var output bytes.Buffer
		if err := run(ctx, []string{arg}, &output); err != nil {
			t.Fatalf("%s returned an error: %v", arg, err)
		}
		if !bytes.Contains(output.Bytes(), []byte("Usage of rebuild-channel-monitor-v2:")) {
			t.Fatalf("%s did not print usage: %s", arg, output.String())
		}
	}
}

func TestRejectInvalidRangeBeforeDatabase(t *testing.T) {
	for _, args := range [][]string{
		{}, {"--from", "invalid", "--to", "invalid"},
		{"--from", "2026-01-01T00:00:00Z", "--to", "2026-01-01T00:00:00Z"},
		{"--from", "2099-01-01T00:00:00Z", "--to", "2099-01-02T00:00:00Z"},
		{"--from", "2026-01-01T00:00:00Z", "--to", "2026-01-11T00:00:00Z"},
	} {
		var output bytes.Buffer
		if err := run(context.Background(), args, &output); err == nil {
			t.Fatalf("expected invalid range: %v", args)
		}
	}
}
