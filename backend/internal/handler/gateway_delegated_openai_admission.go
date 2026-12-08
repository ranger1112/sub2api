package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// acquireDelegatedOpenAIAdmission mirrors the OpenAI handler's runtime and
// half-open gates after the generic gateway holds the ordinary account slot.
// model is already channel-mapped for this attempt, not the public pool alias.
func (h *GatewayHandler) acquireDelegatedOpenAIAdmission(ctx context.Context, account *service.Account, model string, accountRelease func()) (release func(), completeSuccess func(), admitted bool) {
	if h.openAIGatewayService == nil || h.openAIGatewayService.IsOpenAIAccountRequestRuntimeBlocked(account, model, false) {
		if accountRelease != nil {
			accountRelease()
		}
		return nil, nil, false
	}
	capacityRelease, completeSuccess, admitted := h.openAIGatewayService.AcquireOpenAICapacityAdmission(ctx, account)
	if !admitted {
		if accountRelease != nil {
			accountRelease()
		}
		return nil, nil, false
	}
	return func() {
		if capacityRelease != nil {
			capacityRelease()
		}
		if accountRelease != nil {
			accountRelease()
		}
	}, completeSuccess, true
}
