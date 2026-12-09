const i18nT = (key: string, params?: Record<string, unknown>) => {
  const map: Record<string, string> = {
    'channelMonitorV2.matrix.title': '色块矩阵',
    'channelMonitorV2.matrix.description': '趋势色块视图',
    'channelMonitorV2.bucket.minutes': '{count}分钟',
    'channelMonitorV2.matrix.wheelZoomX': '滚轮缩放横向',
    'channelMonitorV2.matrix.resetZoom': '重置缩放',
    'channelMonitorV2.matrix.dimension': '维度',
    'channelMonitorV2.metrics.successRate': '成功率',
    'channelMonitorV2.metrics.ttft': '首 Token',
    'channelMonitorV2.metrics.tps': '每秒 Token',
    'channelMonitorV2.metrics.cacheRate': '缓存率',
    'channelMonitorV2.matrix.scoreLine': '评分 {score}',
    'channelMonitorV2.metrics.successRateValue': '成功率 {value}',
    'channelMonitorV2.metrics.errorRateValue': '错误率 {value}',
    'channelMonitorV2.metrics.rpmValue': 'RPM {value}',
    'channelMonitorV2.metrics.tpmValue': 'TPM {value}',
    'channelMonitorV2.metrics.tpsValue': '每秒 Token {value}',
    'channelMonitorV2.metrics.ttftValue': '首 Token {value}',
    'channelMonitorV2.metrics.durationValue': '时长 {value}',
    'channelMonitorV2.metrics.cacheRateValue': '缓存率 {value}',
    'channelMonitorV2.matrix.noTrafficAt': '{time} 无流量',
    'channelMonitorV2.matrix.noTraffic': '无流量',
    'channelMonitorV2.matrix.legendAria': '图例',
    'channelMonitorV2.matrix.bad': '差',
    'channelMonitorV2.matrix.good': '好',
    'channelMonitorV2.matrix.healthyLegend': '健康',
    'channelMonitorV2.matrix.warningLegend': '警告',
    'channelMonitorV2.matrix.criticalLegend': '异常',
    'channelMonitorV2.matrix.noDataLegend': '无数据',
    'channelMonitorV2.matrix.insufficientSampleLegend': '样本不足',
    'channelMonitorV2.matrix.notApplicableLegend': '不适用',
    'channelMonitorV2.matrix.unknownLegend': '未知',
    'channelMonitorV2.matrix.samplingExplanation': '行汇总按所选窗口评分，每格按{bucket}独立评分',
    'channelMonitorV2.sampleStatus.no_data': '该区间无流量',
    'channelMonitorV2.sampleStatus.insufficient_sample': '有效样本不足',
    'channelMonitorV2.sampleStatus.not_applicable': '不适用',
  }
  const template = map[key] || key
  return template.replace(/\{(\w+)\}/g, (_, name) => String(params?.[name] ?? ''))
}

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: i18nT,
      te: (key: string) => key.startsWith('channelMonitorV2.'),
      locale: { value: 'zh' },
    }),
  }
})

import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import RelayPulseMatrix from '../RelayPulseMatrix.vue'
import type { MonitorHealth, MonitorMetric } from '@/api/channelMonitorV2'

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

function metrics(requestCount: number): MonitorMetric {
  return {
    success_requests: requestCount ? requestCount - 1 : 0,
    error_requests: requestCount ? 1 : 0,
    request_count: requestCount,
    token_count: 100,
    rpm: 1.5,
    tpm: 10.2,
    error_rate: requestCount ? 1 / requestCount : 0,
    cache_rate: 0.5,
    cache_rate_numerator: 50,
    cache_rate_denominator: 100,
    ttft: { sample_count: requestCount, p50_ms: 100, p95_ms: 300, avg_ms: 150 },
    duration: { sample_count: requestCount, p50_ms: 500, p95_ms: 900, avg_ms: 600 },
    upstream_affected_requests: 2,
    upstream_attempt_count: 3,
  }
}

describe('RelayPulseMatrix', () => {
  it('shows privacy-safe hover tooltips and multi-band colors without click modal', async () => {
    const wrapper = mount(RelayPulseMatrix, {
      props: {
        rows: [{
          platform: 'openai',
          group_id: 7,
          group_name: '默认组',
          model: 'gpt-5',
          metrics: metrics(10),
          health,
          buckets: [
            { bucket_start: '2026-08-01T00:00:00Z', metrics: metrics(10), health },
            { bucket_start: '2026-08-01T00:01:00Z', metrics: metrics(0), health },
          ],
        }],
        coverage: {
          requested_start: '2026-08-01T00:00:00Z',
          requested_end: '2026-08-01T00:03:00Z',
          coverage_start: '2026-08-01T00:00:00Z',
          data_through: '2026-08-01T00:03:00Z',
          computed_at: '2026-08-01T00:03:00Z',
          aggregation_lag_seconds: 0,
          coverage_complete: true,
          bucket_seconds: 60,
        },
        healthMode: 'overall',
      },
    })

    const cells = wrapper.findAll('.pulse-cell')
    expect(cells).toHaveLength(3)
    // Hover tooltip content (privacy-safe: no absolute request/error counts)
    const tip = cells[0].text()
    expect(tip).toContain('成功率')
    expect(tip).toContain('90.0%')
    expect(tip).toContain('首 Token')
    expect(tip).toContain('每秒 Token')
    expect(tip).toContain('缓存率')
    expect(tip).toContain('RPM')
    expect(tip).not.toContain('请求数')
    expect(tip).not.toContain('用户错误')
    expect(tip).not.toContain('上游受影响')
    // Summary columns: success · ttft · tokens/s · cache
    const header = wrapper.find('.matrix-header').text()
    expect(header).toContain('成功率')
    expect(header).toContain('首 Token')
    expect(header).toContain('每秒 Token')
    expect(header).toContain('缓存率')
    // Multi-band class from score 52 → score5
    expect(cells[0].classes().some((c) => c.startsWith('health-score'))).toBe(true)
    // Redacted user payloads may have request_count=0 but still include score.
    expect(cells[1].classes().some((c) => c.startsWith('health-score'))).toBe(true)
    expect(cells[2].classes()).toContain('health-no-data')

    // No click-to-open modal
    await cells[0].trigger('click')
    expect(wrapper.find('[role="dialog"]').exists()).toBe(false)

    for (const [score, label, band] of [[49.99999999999999, '49', 'score4'], [50, '50', 'score5'], [79.99999999999999, '79', 'score7'], [80, '80', 'score8']] as const) {
      const row = wrapper.props('rows')[0]
      const capped = { ...health, score, sample_status: 'sufficient' as const }
      await wrapper.setProps({ rows: [{ ...row, health: capped, buckets: [{ ...row.buckets[0], health: capped }] }] })
      expect(wrapper.find('.pulse-cell').classes()).toContain(`health-${band}`)
      expect(wrapper.find('.pulse-cell').text()).toContain(`评分 ${label}`)
    }
  })
})

describe('RelayPulseMatrix sample evidence', () => {
  it('keeps explicit insufficient samples neutral and missing cache absent in redacted rows', () => {
    const redacted = { ...metrics(0), rpm: 0, tpm: 0, cache_observed: false, cache_rate_denominator: 0 }
    const insufficient: MonitorHealth = {
      ...health, sample_status: 'insufficient_sample', error_rate_sample_status: 'insufficient_sample',
      cache_sample_status: 'not_applicable',
    }
    const wrapper = mount(RelayPulseMatrix, {
      props: {
        rows: [{ platform: 'openai', metrics: redacted, health: insufficient, buckets: [
          { bucket_start: '2026-08-01T00:00:00Z', metrics: redacted, health: insufficient },
          { bucket_start: '2026-08-01T00:01:00Z', metrics: redacted, health: { ...insufficient, sample_status: 'no_data', error_rate_sample_status: 'no_data' } },
        ] }],
        coverage: {
          requested_start: '2026-08-01T00:00:00Z', requested_end: '2026-08-01T00:02:00Z',
          coverage_start: '2026-08-01T00:00:00Z', data_through: '2026-08-01T00:02:00Z',
          computed_at: '2026-08-01T00:02:00Z', aggregation_lag_seconds: 0, coverage_complete: true, bucket_seconds: 60,
        },
        healthMode: 'overall', showThroughput: false,
      },
    })
    const cells = wrapper.findAll('.pulse-cell')
    expect(cells[0].classes()).toContain('health-insufficient-sample')
    expect(cells[0].attributes('title')).toContain('有效样本不足')
    expect(cells[0].text()).toContain('评分 —')
    expect(cells[0].text()).toContain('缓存率 —')
    expect(cells[1].text()).toContain('成功率 —')
    expect(cells[1].text()).not.toContain('100.0%')
    expect(cells[1].classes()).toContain('health-no-data')
    expect(wrapper.find('.dimension-cell .status-dot').classes()).toContain('health-insufficient-sample')
  })
})

describe('RelayPulseMatrix independent sampling windows', () => {
  it('separates a rated row from neutral buckets and explains the actual bucket size', async () => {
    const rated: MonitorHealth = { ...health, score: 90, sample_status: 'sufficient' }
    const wrapper = mount(RelayPulseMatrix, {
      props: {
        rows: [{ platform: 'openai', metrics: metrics(100), health: rated, buckets: [
          { bucket_start: '2026-08-01T00:00:00Z', metrics: metrics(1), health: { ...rated, sample_status: 'insufficient_sample' } },
          { bucket_start: '2026-08-01T00:05:00Z', metrics: metrics(0), health: { ...rated, sample_status: 'no_data', error_rate_sample_status: 'no_data' } },
          { bucket_start: '2026-08-01T00:10:00Z', metrics: metrics(0), health: { ...rated, sample_status: 'not_applicable' } },
          { bucket_start: '2026-08-01T00:15:00Z', metrics: metrics(0), health: { overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', minimum_sample: 20 } },
        ] }],
        coverage: {
          requested_start: '2026-08-01T00:00:00Z', requested_end: '2026-08-01T00:25:00Z',
          coverage_start: '2026-08-01T00:00:00Z', data_through: '2026-08-01T00:25:00Z',
          computed_at: '2026-08-01T00:25:00Z', aggregation_lag_seconds: 0, coverage_complete: true, bucket_seconds: 300,
        },
        healthMode: 'overall', showThroughput: false,
      },
    })
    expect(wrapper.find('.dimension-cell .status-dot').classes()).toContain('health-score9')
    const cells = wrapper.findAll('.pulse-cell')
    expect(cells.map((cell) => cell.classes().find((name) => name.startsWith('health-')))).toEqual([
      'health-insufficient-sample', 'health-no-data', 'health-not-applicable', 'health-insufficient-sample', 'health-no-data',
    ])
    expect(cells[0].attributes('aria-label')).toContain('有效样本不足')
    expect(cells[0].attributes('title')).toContain('成功率 0.00%')
    expect(cells[0].attributes('title')).toContain('评分 —')
    expect(cells[1].attributes('aria-label')).toContain('该区间无流量')
    expect(cells[2].attributes('aria-label')).toContain('不适用')
    expect(cells[3].attributes('title')).toContain('评分 —')
    const legend = wrapper.find('[aria-label="图例"]')
    expect(legend.text()).toContain('无数据')
    expect(legend.text()).toContain('样本不足')
    expect(legend.text()).toContain('不适用')
    expect(legend.text()).toContain('未知')
    expect(wrapper.find('[data-testid="matrix-sampling-explanation"]').text()).toContain('5分钟')
    await wrapper.setProps({ coverage: { ...wrapper.props('coverage'), bucket_seconds: 600 } })
    expect(wrapper.find('[data-testid="matrix-sampling-explanation"]').text()).toContain('10分钟')
    wrapper.unmount()
  })
})

describe('RelayPulseMatrix axis range', () => {
  it('uses selected requested range for the X axis even with partial coverage', () => {
    const wrapper = mount(RelayPulseMatrix, {
      props: {
        rows: [{
          platform: 'openai',
          group_id: 7,
          group_name: '默认组',
          model: 'gpt-5',
          metrics: metrics(10),
          health,
          buckets: [
            { bucket_start: '2026-08-01T00:02:00Z', metrics: metrics(10), health },
          ],
        }],
        coverage: {
          requested_start: '2026-08-01T00:00:00Z',
          requested_end: '2026-08-01T00:05:00Z',
          coverage_start: '2026-08-01T00:02:00Z',
          data_through: '2026-08-01T00:03:00Z',
          computed_at: '2026-08-01T00:03:00Z',
          aggregation_lag_seconds: 0,
          coverage_complete: false,
          bucket_seconds: 60,
        },
        healthMode: 'overall',
      },
    })
    // 5 minutes @ 60s buckets → 5 cells spanning the selected range
    expect(wrapper.findAll('.pulse-cell')).toHaveLength(5)
  })
})
