package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type kiroMixedClaimAccountRepo struct {
	*genericPoolTestAccountRepo
}

func (r kiroMixedClaimAccountRepo) ListSchedulableByGroupIDAndPlatforms(ctx context.Context, groupID int64, platforms []string) ([]Account, error) {
	var accounts []Account
	for _, platform := range platforms {
		bucket, err := r.ListSchedulableByGroupIDAndPlatform(ctx, groupID, platform)
		if err != nil {
			return nil, err
		}
		accounts = append(accounts, bucket...)
	}
	return accounts, nil
}

func TestCompositeAnthropicWithKiroFallsBackWhenAnthropicUnavailable(t *testing.T) {
	const groupID = int64(21)
	const model = "claude-sonnet-4-5"
	anthropic := genericPoolTestAccount(211, PlatformAnthropic, groupID, 0, nil, nil)
	kiro := genericPoolTestAccount(212, PlatformKiro, groupID, 1, nil, nil)
	kiro.Type = AccountTypeOAuth
	resolver, _ := newOllamaOwnershipResolver(
		compositeOwnershipScopedRecord{groupID: groupID, platform: PlatformAnthropic, schedulable: true, account: anthropic},
		compositeOwnershipScopedRecord{groupID: groupID, platform: PlatformKiro, schedulable: true, account: kiro},
	)
	decision, err := resolver.Resolve(context.Background(), groupID, model, CompositeRouteEndpointMessages)
	require.NoError(t, err)
	require.Equal(t, PlatformAnthropic, decision.TargetPlatform)
	require.Empty(t, decision.CandidatePlatforms)
	ctx := WithCompositeRouteDecision(context.Background(), decision)
	unavailableUntil := time.Now().Add(time.Hour)
	anthropic.RateLimitResetAt = &unavailableUntil
	svc, repo := newGenericPoolTestService([]Account{anthropic, kiro}, newGenericPoolTestGroup(groupID), &compositePoolTestCache{}, nil)
	svc.accountRepo = kiroMixedClaimAccountRepo{repo}
	require.True(t, svc.isModelSupportedByAccountWithContext(ctx, &kiro, model))
	id := groupID
	selection, err := svc.SelectAccountWithLoadAwareness(ctx, &id, "", model, nil, "", 0)
	require.NoError(t, err)
	require.NotNil(t, selection)
	require.Equal(t, kiro.ID, selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
	require.False(t, compositeMixedSchedulingExpandedAccount(WithResolvedTargetPlatform(context.Background(), PlatformGemini), &kiro))
}
