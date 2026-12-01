package metrics

import (
	"context"
	"errors"
	"slices"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

var logicalCalls = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "hotelflow_client_logical_calls_total",
	Help: "Final outcome of one logical unary call to a dependency, including retries and hedges.",
}, []string{"destination", "handler", "outcome"})

// LogicalCalls wraps the entire retry/hedge chain. An error trailer identifies
// the responding application even when a proxy can return the same gRPC code.
func LogicalCalls(destination string) grpc.UnaryClientInterceptor {
	return func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoke grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		handler := knownMethod(method)
		answered := logicalCalls.WithLabelValues(destination, handler, "answered")
		unanswered := logicalCalls.WithLabelValues(destination, handler, "unanswered")
		var trailer metadata.MD
		err := invoke(ctx, method, req, reply, cc, append(opts, grpc.Trailer(&trailer))...)
		switch {
		case err == nil:
			answered.Inc()
		case errors.Is(ctx.Err(), context.Canceled) && status.Code(err) == codes.Canceled:
			logicalCalls.WithLabelValues(destination, handler, "caller_canceled").Inc()
		case errors.Is(ctx.Err(), context.DeadlineExceeded) && status.Code(err) == codes.DeadlineExceeded:
			unanswered.Inc()
		case slices.Contains(trailer.Get("x-hotelflow-responder"), destination):
			answered.Inc()
		default:
			unanswered.Inc()
		}
		return err
	}
}
