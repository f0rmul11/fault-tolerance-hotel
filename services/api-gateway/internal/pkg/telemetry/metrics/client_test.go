package metrics

import (
	"context"
	"testing"
	"time"

	"api-gateway/internal/pkg/retry"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestLogicalCallOutcome(t *testing.T) {
	const method = "/booking.booking.v1.BookingService/ListBookings"
	for _, tc := range []struct {
		name   string
		code   codes.Code
		origin string
		want   string
	}{
		{"success", codes.OK, "", "answered"},
		{"owner internal", codes.Internal, "booking", "answered"},
		{"owner unavailable", codes.Unavailable, "booking", "answered"},
		{"proxy internal", codes.Internal, "", "unanswered"},
		{"another backend", codes.Unavailable, "other", "unanswered"},
		{"deadline", codes.DeadlineExceeded, "", "unanswered"},
		{"caller canceled", codes.Canceled, "", "caller_canceled"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			if tc.want == "caller_canceled" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			series := logicalCalls.WithLabelValues("booking", knownMethod(method), tc.want)
			before := testutil.ToFloat64(series)
			err := LogicalCalls("booking")(ctx, method, nil, nil, nil, func(_ context.Context, _ string, _, _ any, _ *grpc.ClientConn, opts ...grpc.CallOption) error {
				for _, opt := range opts {
					if trailer, ok := opt.(grpc.TrailerCallOption); ok && tc.origin != "" {
						*trailer.TrailerAddr = metadata.Pairs("x-hotelflow-responder", tc.origin)
					}
				}
				return status.Error(tc.code, "result")
			})
			if status.Code(err) != tc.code || testutil.ToFloat64(series)-before != 1 {
				t.Fatalf("code=%s, counter delta=%v", status.Code(err), testutil.ToFloat64(series)-before)
			}
		})
	}
}

func TestRecoveredRetryCountsOneLogicalSuccess(t *testing.T) {
	const method = "/booking.booking.v1.BookingService/ListBookings"
	success := logicalCalls.WithLabelValues("booking", knownMethod(method), "answered")
	failure := logicalCalls.WithLabelValues("booking", knownMethod(method), "unanswered")
	beforeGood, beforeBad := testutil.ToFloat64(success), testutil.ToFloat64(failure)
	enabled := true
	retryCall := retry.NewRetry(retry.Config{Default: retry.DefaultConfig{MainConfig: retry.MainConfig{Enabled: &enabled, MaxAttempts: 2, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond, RetryableStatusCodes: []string{"Unavailable"}}}}).UnaryClientInterceptor()
	attempts := 0
	err := LogicalCalls("booking")(t.Context(), method, nil, nil, nil, func(ctx context.Context, m string, req, reply any, cc *grpc.ClientConn, opts ...grpc.CallOption) error {
		return retryCall(ctx, m, req, reply, cc, func(context.Context, string, any, any, *grpc.ClientConn, ...grpc.CallOption) error {
			attempts++
			if attempts == 1 {
				return status.Error(codes.Unavailable, "no upstream")
			}
			return nil
		}, opts...)
	})
	if err != nil || attempts != 2 || testutil.ToFloat64(success)-beforeGood != 1 || testutil.ToFloat64(failure) != beforeBad {
		t.Fatalf("attempts=%d, err=%v, answered=%v unanswered=%v", attempts, err, testutil.ToFloat64(success)-beforeGood, testutil.ToFloat64(failure)-beforeBad)
	}
}
