# Bounded channel-monitor error-category repair

This offline command repairs **error categories only** using the current taxonomy (v3). It never changes raw logs, usage, user metrics, latency histograms, metric counters, retention, or watermarks. Earlier v1/v2 history remains unchanged outside the explicitly selected UTC days. Deploy the new version to **all instances first**; old aggregators must not write v1/v2 categories during or after repair.

## Before running

1. Back up the database and verify restore procedures.
2. Use the normal database environment/configuration; the command uses `config.LoadForBootstrap` and `sql.Open`, **not** `InitEnt`, so it does not apply migrations.
3. Obtain separate operator approval before `--execute`. Code approval is not authorization to run against production.
4. Start with a dry run and check its expanded range and counts.

```sh
cd backend
go run ./cmd/rebuild-channel-monitor-v2 \
  --from 2026-12-08T14:40:00Z --to 2026-12-08T16:10:00Z
```

The example covers **the entire UTC day 2026-12-08**, `[2026-12-08T00:00:00Z, 2026-12-09T00:00:00Z)`. The supplied interval is half-open: an end exactly at midnight does not include the following day. The command rejects current/future incomplete days, expanded ranges over seven days, and days outside the surviving seven-day minute retention boundary. At non-midnight run times this usually leaves at most six complete days; it does not silently widen the repair to 90 days.

Dry-run transactions are read-only and use a repeatable-read snapshot. Each SQL statement has a two-minute timeout, lock waits are capped at five seconds, and the CLI run is capped at thirty minutes. A repair requires completed coverage watermarks, retained metric minute bounds, and an exact per-minute/platform/group/model agreement between final-error dedup counts from raw logs, metric `error_requests`, and existing category totals. Each retained category rollup tier must also agree with its minute totals; this prevents an apparently empty minute/raw day from erasing surviving coarse history. Missing raw data, stale/missing rollups, incompatible totals, unknown or mixed per-minute taxonomy versions, or absent coverage causes rejection before deletion. Sparse/empty raw periods are not treated as proof of coverage; no `MIN(raw.created_at)` heuristic is used. A genuinely empty day may pass only with completed watermarks and retained surrounding minute evidence. These bounds are conservative eligibility checks, not proof of complete raw history, and can reject sparse sites. Never delete coarse aggregates or bypass a guard to make a rejected repair pass.

After inspecting the dry run, obtaining execution approval, and taking the backup, repeat the **same range** with `--execute`:

```sh
go run ./cmd/rebuild-channel-monitor-v2 \
  --from 2026-12-08T14:40:00Z --to 2026-12-08T16:10:00Z --execute
```

Execution holds the existing PostgreSQL advisory lock `channel-monitor-v3-aggregator` on a pinned connection; a busy lock fails rather than racing aggregation. Each full UTC day commits atomically: minute category rows are replaced with v3, then category rollups at 5m/1h/12h/1d are rebuilt without same-bucket skipping. Other days and all non-category tables remain untouched. Multi-day requests commit one day at a time; a later failure leaves earlier reported days committed, so rerun the same range after resolving the cause. Reruns are idempotent.

## Output

The header reports mode, taxonomy version, and expanded UTC range. Per-day JSON includes `matched` (deduplicated final errors), `reclassified` (counts moved between per-minute category histogram cells), `before`/`after` category counts, and `executed`. No request IDs, model names, group/user identities, raw messages, bodies, or database credentials are printed. SQL/configuration failures use sanitized messages. Older historical rollups remain v1/v2 or legitimately mixed v1/v2/v3 until their eligible days are repaired; the reader sums all supported versions. Deploying v3 does not automatically reclassify older history.

If retained minute evidence is unavailable, stop. Restore a verified complete source and aggregates in a separate approved process; this command intentionally offers no force flag, watermark reset, or arbitrary full-history rebuild.
