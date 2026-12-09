import { describe, expect, it } from 'vitest'
import {
  formatMonitorMetric,
  healthSampleStatus,
  healthSampleReasonKey,
  hasObservedCache,
  monitorMetricValue,
  formatLatencyKpiSecondary,
  formatLatencyPrivacy,
  formatMonitorMs,
  formatMonitorNumber,
  formatMonitorPercent,
  formatMonitorRate,
  formatMonitorSuccessRate,
  formatMonitorSuccessRateFromError,
  formatMonitorThroughput,
  formatMonitorTokensPerSecond,
  healthScoreClass,
  healthStateClass,
  scoreToBand,
  tokensPerSecondFromTpm,
  ttftDisplayState,
} from '../monitorFormat'
import type { MonitorHealth, MonitorMetric } from '@/api/channelMonitorV2'

describe('monitorFormat accuracy', () => {
  it('converts backend TPM (per minute) to tokens/sec for display', () => {
    expect(tokensPerSecondFromTpm(60)).toBe(1)
    expect(tokensPerSecondFromTpm(6000)).toBe(100)
    expect(formatMonitorTokensPerSecond(60)).toBe('1')
    expect(formatMonitorTokensPerSecond(null)).toBe('0')
  })

  it('formats request/token counts with compact notation above threshold', () => {
    expect(formatMonitorNumber(10)).toBe('10')
    expect(formatMonitorNumber(9999)).toBe('9,999')
    // compact at >= 10000
    expect(formatMonitorNumber(10000)).toMatch(/1/)
    expect(formatMonitorNumber(0)).toBe('0')
  })

  it('formats rates and percents from raw API fractions without hardcoding pretty values', () => {
    expect(formatMonitorRate(12.56)).toBe('12.6')
    expect(formatMonitorPercent(0.1)).toBe('10.0%')
    expect(formatMonitorPercent(0.005)).toBe('0.50%')
    // value < 0.01 uses 2 decimal places (includes exact 0)
    expect(formatMonitorPercent(0)).toBe('0.00%')
    expect(formatMonitorPercent(0.5)).toBe('50.0%')
  })

  it('formats RPM/TPM throughput with K/M compact notation', () => {
    expect(formatMonitorThroughput(12.56)).toBe('12.6')
    expect(formatMonitorThroughput(999)).toMatch(/999/)
    expect(formatMonitorThroughput(1000)).toBe('1.0K')
    expect(formatMonitorThroughput(1500)).toBe('1.5K')
    expect(formatMonitorThroughput(1_000_000)).toBe('1.0M')
    expect(formatMonitorThroughput(1_500_000)).toBe('1.5M')
    expect(formatMonitorThroughput(0)).toBe('0')
  })

  it('formats latency ms/s boundaries from API fields', () => {
    expect(formatMonitorMs(null)).toBe('-')
    expect(formatMonitorMs(300)).toBe('300ms')
    expect(formatMonitorMs(1500)).toBe('1.5s')
    expect(formatMonitorMs(999)).toBe('999ms')
  })

  it('formats KPI secondary latency as AVG · P90 (P50 is primary)', () => {
    expect(formatLatencyKpiSecondary(150, 400)).toBe('AVG 150ms · P90 400ms')
    expect(formatLatencyKpiSecondary(1500, null, 2000)).toBe('AVG 1.5s · P95 2.0s')
    expect(formatLatencyKpiSecondary(null, null)).toBe('-')
  })

  it('computes success rate from success_requests / request_count', () => {
    expect(formatMonitorSuccessRate(9, 10)).toBe('90.0%')
    expect(formatMonitorSuccessRate(0, 0)).toBe('-')
    expect(formatMonitorSuccessRate(1, 3)).toBe('33.3%')
  })

  it('derives success rate from error_rate without absolute counts', () => {
    expect(formatMonitorSuccessRateFromError(0.1)).toBe('90.0%')
    expect(formatMonitorSuccessRateFromError(0)).toBe('100.0%')
  })

  it('maps continuous scores to multi-stop bands', () => {
    expect(scoreToBand(100)).toBe('score10')
    expect(scoreToBand(95)).toBe('score9')
    expect(scoreToBand(49.99999999999999)).toBe('score4')
    expect(scoreToBand(79.99999999999999)).toBe('score7')
    expect(scoreToBand(50)).toBe('score5')
    expect(scoreToBand(80)).toBe('score8')
    expect(scoreToBand(50)).toBe('score5')
    expect(scoreToBand(0)).toBe('score0')
    expect(scoreToBand(null)).toBe('unknown')
  })

  it('builds score-based health classes for matrix cells', () => {
    const health: MonitorHealth = {
      overall: 'warning',
      error_rate: 'warning',
      ttft: 'healthy',
      cache: 'warning',
      score: 52,
      error_rate_score: 40,
      ttft_score: 100,
      cache_score: 50,
      minimum_sample: 20,
    }
    expect(healthScoreClass(health, 'overall', 10)).toBe('health-score5')
    expect(healthScoreClass(health, 'success', 10)).toBe('health-score4')
    expect(healthScoreClass(health, 'ttft', 10)).toBe('health-score10')
    expect(healthScoreClass(health, 'cache', 10)).toBe('health-score5')
    // Redacted user payloads have request_count=0 but keep score fields.
    expect(healthScoreClass(health, 'overall', 0)).toBe('health-score5')
    expect(healthScoreClass({ ...health, score: null }, 'overall', 0)).toBe('health-warning')

    const redactedLowVolumeMetric = {
      request_count: 0,
      rpm: 1.2,
      tpm: 0,
      error_rate: 0,
      ttft: { p50_ms: 800, p90_ms: 1200, p95_ms: 1400, avg_ms: 900 },
      duration: { p50_ms: 1000, p90_ms: 1400, p95_ms: 1600, avg_ms: 1100 },
    } as MonitorMetric
    const unknownHealth: MonitorHealth = {
      overall: 'unknown',
      error_rate: 'unknown',
      ttft: 'unknown',
      cache: 'unknown',
      score: null,
      minimum_sample: 20,
      thresholds: {
        warning_error_rate: 0.02,
        critical_error_rate: 0.05,
        target_ttft_ms: 2500,
        warning_ttft_ms: 4000,
        critical_ttft_ms: 6000,
        warning_cache_rate: 0.2,
        critical_cache_rate: 0.05,
        error_weight: 0.5,
        ttft_weight: 0.3,
        cache_weight: 0.2,
      },
    }
    expect(healthScoreClass(unknownHealth, 'overall', 0, redactedLowVolumeMetric)).toBe('health-insufficient-sample')
  })

  it('prioritizes explicit sample status over stale scores and coarse states', () => {
    const metric = {
      request_count: 0, rpm: 0, tpm: 0, error_rate: 0, cache_rate: 0,
      cache_observed: true, cache_rate_denominator: 0,
      ttft: { p50_ms: 400, sample_count: 0 }, duration: { p50_ms: 800 },
    } as MonitorMetric
    const health: MonitorHealth = {
      overall: 'healthy', error_rate: 'healthy', ttft: 'critical', cache: 'critical',
      score: 100, error_rate_score: 100, ttft_score: 0, cache_score: 0, minimum_sample: 20,
      sample_status: 'insufficient_sample', error_rate_sample_status: 'insufficient_sample',
      ttft_sample_status: 'insufficient_sample', cache_sample_status: 'insufficient_sample',
    }
    for (const mode of ['overall', 'success', 'ttft', 'cache'] as const) {
      expect(healthScoreClass(health, mode, 100, metric)).toBe('health-insufficient-sample')
      expect(healthSampleReasonKey(health, mode, metric)).toBe('channelMonitorV2.sampleStatus.insufficient_sample')
    }
    expect(formatMonitorMetric(metric, 'success', health)).toBe('100.0%')
    expect(formatMonitorMetric(metric, 'cache', health)).toBe('0.00%')
    expect(formatMonitorMetric(metric, 'success', { ...health, error_rate_sample_status: 'no_data' })).toBe('—')
    expect(monitorMetricValue(metric, 'ttft', { ...health, ttft_sample_status: 'not_applicable' })).toBeNull()
    expect(monitorMetricValue(metric, 'cache', { ...health, cache_sample_status: 'not_applicable' })).toBeNull()
    expect(healthScoreClass({ ...health, sample_status: 'no_data' }, 'overall', 100, metric)).toBe('health-no-data')
    expect(healthScoreClass({ ...health, sample_status: 'not_applicable' }, 'overall', 100, metric)).toBe('health-not-applicable')
    expect(healthScoreClass({ ...health, sample_status: 'sufficient' }, 'overall', 0, metric)).toBe('health-score10')
  })

  it('preserves cache applicability after privacy redaction without guessing from the rate', () => {
    const metric = { cache_rate: 0.5, cache_rate_denominator: 0, cache_observed: true } as MonitorMetric
    expect(hasObservedCache(metric)).toBe(true)
    expect(formatMonitorMetric(metric, 'cache')).toBe('50.0%')
    expect(formatMonitorMetric({ ...metric, cache_observed: false }, 'cache')).toBe('—')
    expect(hasObservedCache({ ...metric, cache_observed: false, cache_rate_denominator: 100 })).toBe(false)
    expect(hasObservedCache({ ...metric, cache_observed: undefined, cache_rate_denominator: 100 })).toBe(true)
    expect(formatMonitorMetric({ ...metric, cache_observed: undefined }, 'cache')).toBe('—')
  })

  it('keeps legacy unknown low-volume buckets neutral without threshold inference', () => {
    const health: MonitorHealth = { overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', minimum_sample: 20 }
    const metric = {
      request_count: 1, rpm: 1, error_rate: 1, cache_rate: 0, cache_rate_denominator: 100,
      ttft: { p50_ms: 9000 }, duration: { p50_ms: 10000 },
    } as MonitorMetric
    for (const mode of ['overall', 'success', 'ttft', 'cache'] as const) {
      expect(healthScoreClass(health, mode, 1, metric)).toBe('health-insufficient-sample')
      expect(healthSampleStatus(health, mode, metric)).toBe('insufficient_sample')
    }
    expect(formatMonitorMetric(metric, 'success', health)).toBe('0.00%')
  })

  it('maps health states for status dots', () => {
    expect(healthStateClass('healthy')).toBe('health-healthy')
    expect(healthStateClass(undefined)).toBe('health-unknown')
    expect(healthScoreClass({ overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', minimum_sample: 20, sample_status: 'sufficient' }, 'overall', 0)).toBe('health-unknown')
  })

  it('keeps missing first-token samples neutral instead of critical', () => {
    const health: MonitorHealth = {
      overall: 'healthy',
      error_rate: 'healthy',
      ttft: 'critical',
      cache: 'healthy',
      score: 90,
      error_rate_score: 100,
      ttft_score: null,
      cache_score: 100,
      minimum_sample: 20,
    }
    expect(healthScoreClass(health, 'ttft', 200)).toBe('health-not-applicable')
    expect(ttftDisplayState('critical', { p50_ms: null, sample_count: 0 })).toBe('unknown')
    expect(ttftDisplayState('healthy', { p50_ms: 400, sample_count: 20 })).toBe('healthy')
  })

  it('formats privacy-safe latency lines with avg/p50/p90', () => {
    expect(formatLatencyPrivacy(100, 250, 120, 300)).toBe('AVG 120ms · P50 100ms · P90 250ms')
    expect(formatLatencyPrivacy(100, null, null, 300)).toBe('P50 100ms · P95 300ms')
    expect(formatLatencyPrivacy(null, null)).toBe('-')
  })
})
