import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ChannelStatusV2View from '../ChannelStatusV2View.vue'
import MetricCell from '@/features/channel-monitor-v2/MetricCell.vue'
import type { MonitorHealth, MonitorMetric } from '@/api/channelMonitorV2'

const api = vi.hoisted(() => ({
  getDimensions: vi.fn(), getSnapshot: vi.fn(), getMatrix: vi.fn(),
  getModels: vi.fn(), getUsers: vi.fn(), getErrors: vi.fn(),
}))
vi.mock('@/api/channelMonitorV2', () => api)
vi.mock('vue-router', () => ({ useRoute: () => ({ query: {} }), useRouter: () => ({ replace: vi.fn() }) }))
vi.mock('vue-i18n', async (importOriginal) => {
  const { default: en } = await import('@/i18n/locales/en/channelMonitorV2')
  return {
    ...await importOriginal<typeof import('vue-i18n')>(),
    useI18n: () => ({
      t: (key: string) => key === 'channelMonitorV2.sampleStatus.no_data' ? en.channelMonitorV2.sampleStatus.no_data : key,
      te: () => true, locale: { value: 'en' },
    }),
  }
})
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: false }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError: vi.fn() }) }))
vi.mock('@/utils/featureFlags', () => ({ isChannelMonitorThroughputHidden: () => true, isChannelMonitorUserRankingHidden: () => false }))

const metrics: MonitorMetric = {
  request_count: 0, success_requests: 0, error_requests: 0, token_count: 0, rpm: 0, tpm: 0,
  error_rate: 0, cache_rate: 0, cache_rate_numerator: 0, cache_rate_denominator: 0, cache_observed: false,
  ttft: { sample_count: 0, p50_ms: null, p95_ms: null, avg_ms: null },
  duration: { sample_count: 0, p50_ms: null, p95_ms: null, avg_ms: null },
}
const health: MonitorHealth = {
  overall: 'healthy', error_rate: 'healthy', ttft: 'healthy', score: 100, minimum_sample: 20,
  sample_status: 'no_data', error_rate_sample_status: 'no_data',
  ttft_sample_status: 'not_applicable', cache_sample_status: 'not_applicable',
}
const wrappers: ReturnType<typeof mount>[] = []
afterEach(() => { wrappers.splice(0).forEach((wrapper) => wrapper.unmount()) })

async function render(nextMetrics = metrics, nextHealth = health) {
  const coverage = { data_through: '2026-08-01T00:01:00Z', coverage_complete: true }
  api.getDimensions.mockResolvedValue({ platforms: [], groups: [], models: [] })
  api.getSnapshot.mockResolvedValue({ metrics: nextMetrics, health: nextHealth, coverage, config: { refresh_interval_seconds: 300 }, trend: [] })
  api.getMatrix.mockResolvedValue({ items: [], coverage })
  api.getModels.mockResolvedValue({ items: [{ platform: 'openai', model: 'test-model', metrics: nextMetrics, health: nextHealth }] })
  api.getUsers.mockResolvedValue({ items: [{ rank: 1, display_label: 'test-user', metrics: nextMetrics, is_self: true }] })
  api.getErrors.mockResolvedValue({ items: [] })
  const wrapper = mount(ChannelStatusV2View, {
    global: { stubs: {
      AppLayout: { template: '<main><slot /></main>' }, Icon: true, LoadingSpinner: true,
      Select: true, FilterMultiSelect: true, MonitorTrendChart: true, RelayPulseMatrix: true, MonitorRankBadge: true,
    } },
  })
  wrappers.push(wrapper)
  await flushPromises()
  return wrapper
}

describe('ChannelStatusV2View sample status contract', () => {
  it('never renders empty traffic as 100% or absent cache as 0%, including user rows', async () => {
    const wrapper = await render()
    const cells = wrapper.findAllComponents(MetricCell)
    expect(cells).toHaveLength(3)
    for (const cell of cells) {
      expect(cell.props('value')).toBe('—')
      expect(cell.props('state')).toBe('unknown')
    }
    expect(cells[0].props('title')).toBe('No observations for this metric in this interval')
    expect(cells[2].props('title')).toContain('not_applicable')
    expect(wrapper.find('tbody').text()).not.toContain('100.0%')
    expect(wrapper.find('tbody').text()).not.toContain('0.00%')
    expect(wrapper.find('tbody .status-dot').classes()).toContain('health-no-data')
    const usersTab = wrapper.findAll('[role="tab"]').find((tab) => tab.text().includes('tabs.users'))
    await usersTab!.trigger('click')
    await flushPromises()
    expect(wrapper.find('tbody').text()).toContain('test-user')
    expect(wrapper.find('tbody').text()).not.toContain('0.00%')
  })

  it.each([
    [49, 'health-score4'], [50, 'health-score5'], [79, 'health-score7'], [80, 'health-score8'],
  ])('uses the shared score band for a redacted model score %s', async (score, expectedClass) => {
    const wrapper = await render(metrics, { ...health, score, sample_status: 'sufficient' })
    expect(wrapper.find('tbody .status-dot').classes()).toContain(expectedClass)
  })

  it('keeps not-applicable and legacy unknown model states neutral', async () => {
    const notApplicable = await render(metrics, { ...health, sample_status: 'not_applicable' })
    expect(notApplicable.find('tbody .status-dot').classes()).toContain('health-not-applicable')
    expect(notApplicable.find('tbody .status-dot').attributes('title')).toContain('not_applicable')
    const legacy = await render({ ...metrics, rpm: 1 }, {
      overall: 'unknown', error_rate: 'unknown', ttft: 'unknown', minimum_sample: 20,
    })
    expect(legacy.find('tbody .status-dot').classes()).toContain('health-insufficient-sample')
  })

  it('does not claim no traffic when only first-token observations are missing', async () => {
    const wrapper = await render({ ...metrics, rpm: 5 }, {
      ...health, sample_status: 'sufficient', error_rate_sample_status: 'sufficient', ttft_sample_status: 'no_data',
    })
    const cells = wrapper.findAllComponents(MetricCell)
    expect(cells[0].props('value')).toBe('100.0%')
    expect(cells[0].props('state')).toBe('healthy')
    expect(cells[1].props('value')).toBe('—')
    expect(cells[1].props('state')).toBe('unknown')
    expect(cells[1].props('title')).toBe('No observations for this metric in this interval')
    expect(cells[1].props('title')).not.toContain('No traffic')
  })

  it('shows observed low-volume values neutrally despite stale healthy/critical states', async () => {
    const nextMetrics = { ...metrics, cache_observed: true, cache_rate: 0.4, ttft: { ...metrics.ttft, p50_ms: 200 } }
    const nextHealth: MonitorHealth = {
      ...health, cache: 'critical', sample_status: 'insufficient_sample',
      error_rate_sample_status: 'insufficient_sample', ttft_sample_status: 'insufficient_sample', cache_sample_status: 'insufficient_sample',
    }
    const wrapper = await render(nextMetrics, nextHealth)
    const cells = wrapper.findAllComponents(MetricCell)
    expect(cells.map((cell) => cell.props('value'))).toEqual(['100.0%', '200ms', '40.0%'])
    expect(cells.every((cell) => cell.props('state') === 'unknown')).toBe(true)
    expect(cells.every((cell) => cell.props('title').includes('insufficient_sample'))).toBe(true)
    expect(wrapper.find('tbody .status-dot').classes()).toContain('health-insufficient-sample')
  })
})
