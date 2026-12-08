package service

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2LocalBalanceClassification(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input ChannelMonitorV2ErrorInput
		want  string
	}{
		{"local message", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", ErrorOwner: "client", StatusCode: 403, Message: "Insufficient account balance"}, "quota_or_balance"},
		{"local code", ChannelMonitorV2ErrorInput{ErrorSource: " CLIENT_REQUEST ", StatusCode: 403, Message: "INSUFFICIENT_BALANCE"}, "quota_or_balance"},
		{"provider forbidden", ChannelMonitorV2ErrorInput{ErrorSource: "upstream_http", ErrorOwner: "provider", StatusCode: 403, Message: "Insufficient account balance"}, "upstream_forbidden"},
		{"provider code", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", ErrorOwner: "provider", StatusCode: 403, Message: "INSUFFICIENT_BALANCE"}, "upstream_forbidden"},
		{"upstream status", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, UpstreamStatusCode: 403, Message: "Insufficient account balance"}, "upstream_forbidden"},
		{"upstream evidence", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, HasUpstreamEvidence: true, Message: "INSUFFICIENT_BALANCE"}, "upstream_forbidden"},
		{"wrong status", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 502, Message: "Insufficient account balance"}, "internal"},
		{"real 502", ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 502}, "upstream_5xx"},
		{"real http2", ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 502, Message: "http2 connection lost"}, "transport_or_stream"},
		{"legacy provider quota", ChannelMonitorV2ErrorInput{ErrorOwner: "provider", StatusCode: 403, Message: "insufficient quota"}, "quota_or_balance"},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, ClassifyChannelMonitorV2Error(tc.input)) })
	}
}

func TestChannelMonitorV2ScoringSampleStates(t *testing.T) {
	zero, few := int64(0), int64(3)
	for _, tc := range []struct {
		name                string
		metric              ChannelMonitorV2Metric
		sample, ttft, cache string
	}{
		{"empty", ChannelMonitorV2Metric{}, "no_data", "no_data", "not_applicable"},
		{"low sample without cache", ChannelMonitorV2Metric{RequestCount: 3}, "insufficient_sample", "no_data", "not_applicable"},
		{"low sample observed cache", ChannelMonitorV2Metric{RequestCount: 3, CacheRateDenominator: 5000}, "insufficient_sample", "no_data", "insufficient_sample"},
		{"ignored only", ChannelMonitorV2Metric{RequestCount: 100, ScoringRequestCount: &zero}, "insufficient_sample", "no_data", "not_applicable"},
		{"ignored dilute sample", ChannelMonitorV2Metric{RequestCount: 100, ScoringRequestCount: &few}, "insufficient_sample", "no_data", "not_applicable"},
		{"enough no cache no ttft", ChannelMonitorV2Metric{RequestCount: 50}, "sufficient", "no_data", "not_applicable"},
		{"ttft count without measurement", ChannelMonitorV2Metric{RequestCount: 50, TTFT: ChannelMonitorV2Latency{SampleCount: 50}}, "sufficient", "no_data", "not_applicable"},
		{"actual cache denominator one", ChannelMonitorV2Metric{RequestCount: 50, CacheRateDenominator: 1}, "sufficient", "no_data", "sufficient"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := ChannelMonitorV2HealthFor(tc.metric)
			require.Equal(t, tc.sample, h.SampleStatus)
			require.Equal(t, tc.sample, h.ErrorRateSampleStatus)
			require.Equal(t, tc.ttft, h.TTFTSampleStatus)
			require.Equal(t, tc.cache, h.CacheSampleStatus)
			if tc.sample != "sufficient" {
				require.Nil(t, h.Score)
				require.Equal(t, "unknown", h.Overall)
			}
			if tc.cache == "not_applicable" {
				require.Nil(t, h.CacheScore)
				require.Equal(t, "unknown", h.Cache)
			}
		})
	}
}

func TestChannelMonitorV2CacheCannotChangeOverall(t *testing.T) {
	p50 := int64(1000)
	metric := ChannelMonitorV2Metric{RequestCount: 100, TTFT: ChannelMonitorV2Latency{SampleCount: 100, P50Ms: &p50}}
	thresholds := DefaultChannelMonitorV2HealthThresholds()
	thresholds.WarningCacheRate, thresholds.CriticalCacheRate = .8, .5
	baseline := ChannelMonitorV2HealthForWithThresholds(metric, thresholds)
	for _, rate := range []float64{0, .4, 1} {
		metric.CacheRate, metric.CacheRateDenominator = rate, 100
		h := ChannelMonitorV2HealthForWithThresholds(metric, thresholds)
		require.Equal(t, baseline.Score, h.Score)
		require.Equal(t, baseline.Overall, h.Overall)
		require.InDelta(t, 100*rate, *h.CacheScore, 0.001)
	}
}

func TestChannelMonitorV2AlertsCannotBeDiluted(t *testing.T) {
	for _, tc := range []struct {
		name      string
		errorRate float64
		ttft      int64
		band      string
		cap       float64
	}{
		{"warning error", .05, 1000, "warning", 80},
		{"critical error", .20, 1000, "critical", 50},
		{"warning ttft", 0, 4000, "warning", 80},
		{"critical ttft", 0, 10000, "critical", 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			thresholds := DefaultChannelMonitorV2HealthThresholds()
			thresholds.ErrorWeight, thresholds.TTFTWeight = .999, .001
			if tc.errorRate > 0 {
				thresholds.ErrorWeight, thresholds.TTFTWeight = .001, .999
			}
			h := ChannelMonitorV2HealthForWithThresholds(ChannelMonitorV2Metric{RequestCount: 100, ErrorRate: tc.errorRate, TTFT: ChannelMonitorV2Latency{SampleCount: 100, P50Ms: &tc.ttft}}, thresholds)
			require.Equal(t, tc.band, h.Overall)
			require.Less(t, *h.Score, tc.cap)
		})
	}
}

func TestChannelMonitorV2SafeWeights(t *testing.T) {
	for _, weights := range [][3]float64{{0, 0, 1}, {-1, -2, -3}, {math.NaN(), math.Inf(1), math.Inf(-1)}, {math.MaxFloat64, math.MaxFloat64, 0}, {0, 1, 0}, {1, 0, 0}} {
		thresholds := DefaultChannelMonitorV2HealthThresholds()
		thresholds.ErrorWeight, thresholds.TTFTWeight, thresholds.CacheWeight = weights[0], weights[1], weights[2]
		p50 := int64(1000)
		h := ChannelMonitorV2HealthForWithThresholds(ChannelMonitorV2Metric{RequestCount: 100, TTFT: ChannelMonitorV2Latency{SampleCount: 100, P50Ms: &p50}}, thresholds)
		require.NotNil(t, h.Score)
		require.InDelta(t, 100, *h.Score, .001)
		_, err := json.Marshal(h)
		require.NoError(t, err)
	}
	thresholds := NormalizeChannelMonitorV2HealthThresholds(ChannelMonitorV2HealthThresholds{CacheWeight: 1})
	require.InDelta(t, 3, thresholds.ErrorWeight/thresholds.TTFTWeight, .001)
}

func TestChannelMonitorV2MissingWeightedSignalFallsBackToEligibleSignal(t *testing.T) {
	p50 := int64(1000)
	for _, samples := range []int64{0, 49} {
		for _, errorRate := range []float64{0, 1} {
			thresholds := DefaultChannelMonitorV2HealthThresholds()
			thresholds.ErrorWeight, thresholds.TTFTWeight = 0, 1
			health := ChannelMonitorV2HealthForWithThresholds(ChannelMonitorV2Metric{
				RequestCount: 100, ErrorRate: errorRate,
				TTFT: ChannelMonitorV2Latency{SampleCount: samples, P50Ms: &p50},
			}, thresholds)
			require.Equal(t, "sufficient", health.SampleStatus)
			require.NotNil(t, health.Score)
			if errorRate == 0 {
				require.Equal(t, "healthy", health.Overall)
				require.Equal(t, 100.0, *health.Score)
			} else {
				require.Equal(t, "critical", health.Overall)
				require.Zero(t, *health.Score)
			}
		}
	}
}

func TestChannelMonitorV2RedactionKeepsObservationAndSampleState(t *testing.T) {
	count := int64(100)
	metric := ChannelMonitorV2Metric{RequestCount: count, ScoringRequestCount: &count, CacheObserved: true, CacheRateDenominator: 100, CacheRate: .4}
	health := ChannelMonitorV2HealthFor(metric)
	redactChannelMonitorV2Metric(&metric, true)
	require.Nil(t, metric.ScoringRequestCount)
	require.True(t, metric.CacheObserved)
	require.Zero(t, metric.CacheRateDenominator)
	require.Equal(t, "sufficient", health.CacheSampleStatus)
	require.InDelta(t, .4, metric.CacheRate, .001)
	data, err := json.Marshal(metric)
	require.NoError(t, err)
	require.NotContains(t, string(data), "scoring_request_count")
}
