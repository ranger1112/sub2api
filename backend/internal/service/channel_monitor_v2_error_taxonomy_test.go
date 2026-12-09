package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorV2LocalAndModelErrorClassification(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input ChannelMonitorV2ErrorInput
		want  string
	}{
		{"local balance message", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, Message: "Insufficient account balance"}, "quota_or_balance"},
		{"local balance code", ChannelMonitorV2ErrorInput{ErrorSource: " CLIENT_REQUEST ", StatusCode: 403, Message: "INSUFFICIENT_BALANCE"}, "quota_or_balance"},
		{"provider balance", ChannelMonitorV2ErrorInput{ErrorSource: "upstream_http", ErrorOwner: "provider", StatusCode: 403, Message: "Insufficient account balance"}, "upstream_forbidden"},
		{"balance upstream status", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, UpstreamStatusCode: 403, Message: "INSUFFICIENT_BALANCE"}, "upstream_forbidden"},
		{"balance upstream evidence", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 403, HasUpstreamEvidence: true, Message: "INSUFFICIENT_BALANCE"}, "upstream_forbidden"},
		{"local quota code", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: `{"error":{"type":"rate_limit_error","code":"API_KEY_QUOTA_EXHAUSTED"}}`}, "quota_or_balance"},
		{"local quota openai", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: `{"error":{"type":"insufficient_quota","message":"API key 额度已用完"}}`}, "quota_or_balance"},
		{"local quota google", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: `{"error":{"code":429,"message":"API key 额度已用完","status":"RESOURCE_EXHAUSTED"}}`}, "quota_or_balance"},
		{"provider quota code", ChannelMonitorV2ErrorInput{ErrorSource: "upstream_http", ErrorOwner: "provider", StatusCode: 429, Message: "insufficient_quota"}, "rate_or_capacity"},
		{"quota upstream evidence", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, HasUpstreamEvidence: true, Message: "API_KEY_QUOTA_EXHAUSTED"}, "rate_or_capacity"},
		{"local concurrency", ChannelMonitorV2ErrorInput{ErrorSource: "client_request", StatusCode: 429, Message: "concurrency limit"}, "rate_or_capacity"},
		{"model wrapper", ChannelMonitorV2ErrorInput{ErrorType: "invalid_request_error", StatusCode: 400, Message: `{"error":{"code":"model_not_found","message":"Unavailable on account"}}`}, "model_unsupported"},
		{"modelnotfound", ChannelMonitorV2ErrorInput{StatusCode: 404, Message: "ModelNotFound"}, "model_unsupported"},
		{"unknownmodel", ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "UnknownModel"}, "model_unsupported"},
		{"provider unknown model", ChannelMonitorV2ErrorInput{StatusCode: 400, UpstreamStatusCode: 400, ErrorOwner: "provider", Message: "unknown provider for model"}, "model_unsupported"},
		{"plan gated model", ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "The model is not supported when using Codex with a ChatGPT account."}, "model_unsupported"},
		{"ordinary invalid request", ChannelMonitorV2ErrorInput{ErrorType: "invalid_request_error", StatusCode: 400, Message: "missing required parameter"}, "invalid_request"},
		{"endpoint missing", ChannelMonitorV2ErrorInput{StatusCode: 404, Message: "endpoint not found"}, "not_found"},
		{"pool unavailable", ChannelMonitorV2ErrorInput{StatusCode: 503, ErrorOwner: "system", Message: "no available accounts"}, "account_pool_unavailable"},
		{"real forbidden nested model", ChannelMonitorV2ErrorInput{StatusCode: 403, ErrorOwner: "provider", Message: "model_not_found"}, "upstream_forbidden"},
		{"real capacity nested model", ChannelMonitorV2ErrorInput{StatusCode: 429, ErrorOwner: "provider", Message: "model_not_found"}, "rate_or_capacity"},
		{"real 502 nested model", ChannelMonitorV2ErrorInput{StatusCode: 502, ErrorOwner: "provider", Message: "previous model_not_found"}, "upstream_5xx"},
		{"original invalid request precedence", ChannelMonitorV2ErrorInput{StatusCode: 502, ErrorOwner: "provider", Message: "invalid_request_error: model_not_found"}, "invalid_request"},
		{"original auth precedence", ChannelMonitorV2ErrorInput{StatusCode: 401, Message: "http2 stream error"}, "authentication"},
		{"original quota precedence", ChannelMonitorV2ErrorInput{StatusCode: 502, ErrorOwner: "provider", Message: "subscription error"}, "quota_or_balance"},
		{"explicit local missing model", ChannelMonitorV2ErrorInput{ErrorType: "model_not_found", StatusCode: 404, Message: "no available OpenAI accounts supporting model: missing"}, "model_unsupported"},
		{"ordinary supporting model pool", ChannelMonitorV2ErrorInput{StatusCode: 503, Message: "no available OpenAI accounts supporting model: existing"}, "internal"},
		{"real upstream 502", ChannelMonitorV2ErrorInput{StatusCode: 400, UpstreamStatusCode: 502, Message: "model_not_found"}, "upstream_5xx"},
		{"http2 nested model", ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "http2 stream error; previous model_not_found"}, "transport_or_stream"},
		{"timeout nested model", ChannelMonitorV2ErrorInput{StatusCode: 400, Message: "deadline exceeded; previous model_not_found"}, "timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, ClassifyChannelMonitorV2Error(tc.input)) })
	}
}
