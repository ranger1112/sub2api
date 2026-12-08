//go:build unit

package handler

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestDelegatedOpenAIAdmission_CapacityReleaseAndOwnedSuccess(t *testing.T) {
	for _, active := range []bool{true, false} {
		t.Run(map[bool]string{true: "cooldown", false: "half-open"}[active], func(t *testing.T) {
			deadline := time.Now().Add(-time.Second)
			if active {
				deadline = time.Now().Add(time.Minute)
			}
			store := &capacityAdmissionStore{state: &service.OpenAICapacityQuarantineState{AccountID: 71, State: "open_initial", CooldownUntil: deadline}}
			openAI, _ := newCapacityAdmissionHandler(t, store)
			h := &GatewayHandler{openAIGatewayService: openAI.gatewayService}
			released := 0
			release, success, admitted := h.acquireDelegatedOpenAIAdmission(context.Background(), capacitySlotSelection().Account, "gpt-5.4", func() { released++ })
			if active {
				require.False(t, admitted)
				require.Nil(t, release)
				require.Equal(t, 1, released)
				return
			}
			require.True(t, admitted)
			success()
			release()
			require.Equal(t, 1, released)
			store.mu.Lock()
			defer store.mu.Unlock()
			require.Equal(t, "closed", store.state.State)
		})
	}
}

func TestDelegatedOpenAIAdmission_TicketGateUsesMappedModel(t *testing.T) {
	gateway := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, &config.Config{Gateway: config.GatewayConfig{
		OpenAICodexTicket: config.OpenAICodexTicketConfig{Enabled: true, TargetLength: 292, TTLSeconds: 3600, FailClosed: true, Models: []string{"gpt-6-astra"}},
	}}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	h := &GatewayHandler{openAIGatewayService: gateway}
	account := &service.Account{ID: 71, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"access_token": "test", "chatgpt_account_id": "test"}}
	for _, tc := range []struct {
		model    string
		admitted bool
	}{{"gpt-6-astra", false}, {"gpt-5.4", true}} {
		t.Run(tc.model, func(t *testing.T) {
			released := 0
			release, _, admitted := h.acquireDelegatedOpenAIAdmission(context.Background(), account, tc.model, func() { released++ })
			require.Equal(t, tc.admitted, admitted)
			if release != nil {
				release()
			}
			require.Equal(t, 1, released)
		})
	}
}
