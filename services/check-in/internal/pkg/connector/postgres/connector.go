package postgres

import (
	"context"

	"check-in/internal/pkg/closer"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

func Pool(ctx context.Context, dsn string, settings Config) (*pgxpool.Pool, error) {
	// конфигурируем пул
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}

	cfg.ConnConfig.Tracer = Tracer{}
	cfg.MaxConns = settings.MaxConnections
	cfg.MinConns = settings.MinConnections
	cfg.MinIdleConns = settings.MaxIdleConnections
	cfg.MaxConnLifetime = settings.MaxConnLifetime

	// создаем пул
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}

	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	collector := NewPoolCollector(pool)
	if err = prometheus.Register(collector); err != nil {
		pool.Close()
		return nil, err
	}
	closer.Add(func() error {
		prometheus.Unregister(collector)
		pool.Close()
		return nil
	})
	return pool, nil
}
