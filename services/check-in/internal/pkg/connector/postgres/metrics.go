package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type queryNameKey struct{}
type queryStartKey struct{}
type acquireStartKey struct{}

// WithQueryName labels a storage operation. Callers pass a constant snake_case alias.
func WithQueryName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, queryNameKey{}, name)
}

var durationBuckets = []float64{0.00005, 0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10, 30}

var queryDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "hotelflow_postgres_query_duration_seconds",
	Help:    "Client-side SQL duration after pool acquisition, through completion or rows close.",
	Buckets: durationBuckets,
}, []string{"query_name", "result"})

var acquireDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "hotelflow_postgres_pool_acquire_duration_seconds",
	Help:    "Duration of pgxpool Acquire attempts, including waiting and connection setup.",
	Buckets: durationBuckets,
}, []string{"result"})

type Tracer struct{}

func (Tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryStartKey{}, time.Now())
}

func (Tracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	start := ctx.Value(queryStartKey{}).(time.Time)
	name, _ := ctx.Value(queryNameKey{}).(string)
	if name == "" {
		name = "unlabeled"
	}
	queryDuration.WithLabelValues(name, result(data.Err)).Observe(time.Since(start).Seconds())
}

func (Tracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	return context.WithValue(ctx, acquireStartKey{}, time.Now())
}

func (Tracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, data pgxpool.TraceAcquireEndData) {
	start := ctx.Value(acquireStartKey{}).(time.Time)
	acquireDuration.WithLabelValues(result(data.Err)).Observe(time.Since(start).Seconds())
}

func result(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "canceled"
	default:
		return "error"
	}
}

var (
	connections = prometheus.NewDesc("hotelflow_postgres_pool_connections", "Connections in each pgxpool state.", []string{"state"}, nil)
	capacity    = prometheus.NewDesc("hotelflow_postgres_pool_max_connections", "Configured pgxpool capacity.", nil, nil)
	waited      = prometheus.NewDesc("hotelflow_postgres_pool_waited_acquires_total", "Successful acquires that waited for an available connection.", nil, nil)
	waitTime    = prometheus.NewDesc("hotelflow_postgres_pool_wait_seconds_total", "Cumulative waiting time of successful acquires from an empty pool.", nil, nil)
)

type poolCollector struct{ pool *pgxpool.Pool }

func NewPoolCollector(pool *pgxpool.Pool) prometheus.Collector { return poolCollector{pool: pool} }

func (poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- connections
	ch <- capacity
	ch <- waited
	ch <- waitTime
}

func (c poolCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.pool.Stat()
	ch <- prometheus.MustNewConstMetric(connections, prometheus.GaugeValue, float64(s.AcquiredConns()), "acquired")
	ch <- prometheus.MustNewConstMetric(connections, prometheus.GaugeValue, float64(s.IdleConns()), "idle")
	ch <- prometheus.MustNewConstMetric(connections, prometheus.GaugeValue, float64(s.ConstructingConns()), "constructing")
	ch <- prometheus.MustNewConstMetric(capacity, prometheus.GaugeValue, float64(s.MaxConns()))
	ch <- prometheus.MustNewConstMetric(waited, prometheus.CounterValue, float64(s.EmptyAcquireCount()))
	ch <- prometheus.MustNewConstMetric(waitTime, prometheus.CounterValue, s.EmptyAcquireWaitTime().Seconds())
}
