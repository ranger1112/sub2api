//go:build unit

package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestOpenAICodexTicketGate_CompositeChannelUsesSelectedPlatform(t *testing.T) {
	for _, tc := range []struct {
		name        string
		publicModel string
		mappedModel string
		blocked     bool
	}{
		{"gated public maps to ungated upstream", "gpt-6-astra", "gpt-5.4", false},
		{"ungated public maps to gated upstream", "public-alias", "gpt-6-astra", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groupID := poolAttemptGroupID
			channel := newPoolAttemptChannelService(t, Channel{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelMapping: map[string]map[string]string{
					PlatformOpenAI:   {tc.publicModel: tc.mappedModel},
					PlatformDeepseek: {tc.publicModel: "gpt-6-astra"},
				},
			})
			svc := &OpenAIGatewayService{channelService: channel, cfg: &config.Config{Gateway: config.GatewayConfig{
				OpenAICodexTicket: config.OpenAICodexTicketConfig{
					Enabled: true, TargetLength: 292, TTLSeconds: 3600, FailClosed: true, Models: []string{"gpt-6-astra"},
				},
			}}}
			svc.cfg.Gateway.OpenAICompactModel = "gpt-5.4"
			account := ticketTestAccount(41)
			ctx := WithCompositeCandidatePlatforms(context.Background(), []string{PlatformOpenAI, PlatformDeepseek})
			require.Equal(t, tc.blocked, svc.isOpenAIAccountRequestRuntimeBlockedForContext(ctx, &groupID, account, tc.publicModel, false))
			compactCtx := WithOpenAIForwardModel(ctx, tc.publicModel, true)
			require.False(t, svc.isOpenAIAccountRequestRuntimeBlockedForContext(compactCtx, &groupID, account, tc.publicModel, false), "fresh checks retain normal capability filtering but must use compact ticket prediction")
			require.True(t, openAICompositePoolActive(ctx), "candidate context must remain a pool")
			_, resolved := ResolvedTargetPlatformFromContext(ctx)
			require.False(t, resolved, "candidate platform must not leak into shared context")
			require.Equal(t, tc.publicModel == "gpt-6-astra", svc.isOpenAIAccountRequestRuntimeBlockedForContext(context.Background(), &groupID, account, tc.publicModel, false), "non-pool requests already carry their channel mapping")

			for _, mode := range []string{"legacy", "load", "advanced", "compact_legacy", "compact_load", "compact_advanced"} {
				t.Run(mode, func(t *testing.T) {
					candidate := *account
					candidate.Status = StatusActive
					candidate.Schedulable = true
					candidate.Concurrency = 1
					candidate.GroupIDs = []int64{groupID}
					candidate.Credentials["model_mapping"] = map[string]any{tc.publicModel: tc.publicModel}
					gateway := newCompositePoolTestService([]Account{candidate}, &compositePoolTestCache{})
					gateway.cfg = svc.cfg
					gateway.channelService = channel
					var selected *Account
					var err error
					compact := strings.HasPrefix(mode, "compact_")
					switch strings.TrimPrefix(mode, "compact_") {
					case "legacy":
						selected, err = gateway.selectAccountForModelWithExclusions(ctx, &groupID, PlatformOpenAI, "", tc.publicModel, nil, compact, 0, "", false)
					case "load":
						gateway.cfg.Gateway.Scheduling.LoadBatchEnabled = true
						var result *AccountSelectionResult
						result, err = gateway.selectAccountWithLoadAwareness(ctx, &groupID, PlatformOpenAI, "", tc.publicModel, nil, compact, "", false, OpenAIUpstreamTransportAny)
						if result != nil {
							selected = result.Account
							if result.ReleaseFunc != nil {
								result.ReleaseFunc()
							}
						}
					case "advanced":
						resetOpenAIAdvancedSchedulerSettingCacheForTest()
						defer resetOpenAIAdvancedSchedulerSettingCacheForTest()
						gateway.rateLimitService = newOpenAIAdvancedSchedulerRateLimitService("true")
						var result *AccountSelectionResult
						result, _, err = gateway.SelectAccountWithScheduler(ctx, &groupID, "", "", tc.publicModel, nil, "", compact)
						if result != nil {
							selected = result.Account
							if result.ReleaseFunc != nil {
								result.ReleaseFunc()
							}
						}
					}
					if tc.blocked && !compact {
						require.Error(t, err)
						require.Nil(t, selected)
					} else {
						require.NoError(t, err)
						require.NotNil(t, selected)
						require.Equal(t, account.ID, selected.ID)
					}
				})
			}
		})
	}
}
