import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import MonitorTrendChart from '../MonitorTrendChart.vue'
import type { MonitorHealth, MonitorMetric } from '@/api/channelMonitorV2'

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key, locale: { value: 'en' } }),
}))
vi.mock('vue-chartjs', () => ({ Line: { name: 'Line', props: ['data', 'options'], template: '<div />' } }))

const metric: MonitorMetric = {
  success_requests: 0, error_requests: 0, request_count: 0, token_count: 0,
  rpm: 0, tpm: 0, error_rate: 0, cache_rate: 0.5,
  cache_rate_numerator: 0, cache_rate_denominator: 0, cache_observed: true,
  ttft: { sample_count: 0, p50_ms: 400, p95_ms: 800, avg_ms: 450 },
  duration: { sample_count: 0, p50_ms: 800, p95_ms: 1200, avg_ms: 900 },
}
const health: MonitorHealth = {
  overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', cache: 'unknown', minimum_sample: 20,
  sample_status: 'insufficient_sample', error_rate_sample_status: 'insufficient_sample',
  ttft_sample_status: 'insufficient_sample', cache_sample_status: 'insufficient_sample',
}

describe('MonitorTrendChart observation gaps', () => {
  it('preserves no-data and not-applicable gaps and observed redacted rates', () => {
    const wrapper = mount(MonitorTrendChart, {
      props: {
        coverage: null,
        trend: [
          { bucket_start: '2026-08-01T00:00:00Z', metrics: metric, health },
          { bucket_start: '2026-08-01T00:01:00Z', metrics: { ...metric, cache_observed: false }, health: {
            ...health, error_rate_sample_status: 'no_data', cache_sample_status: 'not_applicable', ttft_sample_status: 'not_applicable',
          } },
          { bucket_start: '2026-08-01T00:02:00Z', metrics: metric, health },
        ],
      },
    })
    const chart = wrapper.findComponent({ name: 'Line' })
    const datasets = chart.props('data').datasets
    expect(datasets[0].data).toEqual([0, null, 0])
    expect(datasets[1].data).toEqual([50, null, 50])
    expect(datasets[2].data).toEqual([400, null, 400])
    expect(datasets[2].spanGaps).toBe(false)
    const tooltip = chart.props('options').plugins.tooltip.callbacks.label({
      dataset: datasets[1], parsed: { y: 50 }, dataIndex: 0, datasetIndex: 1,
    })
    expect(tooltip).toContain('50.0%')
    expect(tooltip).toContain('insufficient_sample')
  })
})
