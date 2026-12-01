package internal

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/not-for-prod/clay/server"
	"github.com/not-for-prod/clay/transport"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	"review/config"
	"review/internal/app/echo/v1"
	reviewapp "review/internal/app/review/v1"
	"review/internal/application/usecase"
	"review/internal/infrastructure/messagebus"
	"review/internal/infrastructure/outbox/rating_events"
	"review/internal/infrastructure/storage"
	"review/internal/pkg/closer"
	"review/internal/pkg/connector/postgres"
	"review/internal/pkg/grpc/intercept"
	"review/internal/pkg/grpcdesc"
	"review/internal/pkg/healthcheck"
	"review/internal/pkg/loadshedding"
	"review/internal/pkg/outbox"
	echoV1 "review/internal/pkg/pb/review/echo/v1"
	businessV1 "review/internal/pkg/pb/review/review/v1"
	"review/internal/pkg/telemetry"
	"review/internal/pkg/telemetry/metrics"
	"review/internal/pkg/telemetry/traces"
	"review/internal/pkg/worker"
)

func (a *App) initControllers(_ context.Context) error {
	a.controllers = []transport.ServiceDesc{
		grpcdesc.New(func(server *grpc.Server) {
			echoV1.RegisterEchoServiceServer(server, echo.NewEchoService())
			businessV1.RegisterReviewServiceServer(server, reviewapp.New(a.usecases))
		}),
	}
	return nil
}

func (a *App) initMainServer(ctx context.Context) error {
	serverReady := make(chan struct{})
	var readyOnce sync.Once

	// init server (htt,grpc)
	a.mainServer = server.NewServer(
		config.Instance().GrpcServer.Port,
		server.WithHTTPPort(config.Instance().HttpServer.Port),
		server.WithHTTPMiddlewares(traces.HTTP, func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// HTTP Serve starts after both Clay servers have been initialized.
				readyOnce.Do(func() {
					close(serverReady)
				})
				next.ServeHTTP(w, r)
			})
		}),
		server.WithGRPCOpts(
			grpc.StatsHandler(traces.ServerHandler()),
			grpc.StatsHandler(metrics.ServerHandler()),
			grpc.InTapHandle(metrics.TapHandler),
			grpc.ChainUnaryInterceptor(reviewUnaryInterceptors(config.Instance().LoadShedding)...),
			grpc.KeepaliveParams(keepalive.ServerParameters{
				MaxConnectionIdle: config.Instance().GrpcServer.MaxConnectionIdle,
				MaxConnectionAge:  config.Instance().GrpcServer.MaxConnectionAge,
				Time:              config.Instance().GrpcServer.Time,
				Timeout:           config.Instance().GrpcServer.Timeout,
			}),
		),
	)

	a.publicCloser.Add(func() error {
		atomic.StoreInt32(&a.terminated, 1)
		gracefulCtx, cancel := context.WithTimeout(context.Background(), config.Instance().Graceful.Timeout)
		defer cancel()

		slog.Info("Ожидание прекращения нового трафика", "delay", config.Instance().Graceful.Delay)
		time.Sleep(config.Instance().Graceful.Delay)

		// Synchronize Stop with Clay initialization, including a shutdown before
		// the first external request. The admin listener starts independently.
		client := &http.Client{
			Timeout: 100 * time.Millisecond,
			Transport: &http.Transport{
				DisableKeepAlives: true,
			},
		}
		defer client.CloseIdleConnections()
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
	waiting:
		for {
			select {
			case <-serverReady:
				break waiting
			case <-gracefulCtx.Done():
				return fmt.Errorf("review: server did not finish initialization: %w", gracefulCtx.Err())
			case <-ticker.C:
				response, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/swagger.json", config.Instance().HttpServer.Port))
				if err == nil {
					response.Body.Close()
				}
			}
		}

		done := make(chan struct{})
		go func() {
			err := a.mainServer.Stop(gracefulCtx)
			if err != nil {
				slog.Error("Не удалось остановить основной сервер", "error", err)
			}
			close(done)
		}()

		select {
		case <-done:
			slog.Info("Основной сервер остановлен", "service", "review")
		case <-gracefulCtx.Done():
			err := fmt.Errorf("review: error while graceful shutdown server: %w", gracefulCtx.Err())
			// Do not call Stop again: Clay GracefulStop does not honor the context.
			// Returning lets main exit after closers complete.
			return fmt.Errorf("review: stopped: %w", err)
		}
		return nil
	})

	return nil
}

func (a *App) initAdminServer(ctx context.Context) error {
	// init admin listener
	lis, err := net.Listen("tcp", fmt.Sprintf(":%v", config.Instance().HttpServer.AdminPort))
	if err != nil {
		return fmt.Errorf("failed to init admin listener: %w", err)
	}

	a.adminListener = lis

	// init healthcheck for admin server
	if err = a.initHealthCheck(ctx); err != nil {
		return fmt.Errorf("failed to init healthcheck: %w", err)
	}

	a.adminMux = chi.NewMux()

	a.adminMux.Mount("/debug", chimw.Profiler())

	// register healthcheck
	a.adminMux.HandleFunc(healthcheck.LivenessPath, a.healthCheck.LiveEndpoint)
	a.adminMux.HandleFunc(healthcheck.ReadinessPath, a.healthCheck.ReadyEndpoint)
	a.adminMux.HandleFunc(healthcheck.StartupPath, a.healthCheck.StartupEndpoint)

	return nil
}

func (a *App) initGrpcConn(_ context.Context) error {
	for srv, address := range config.Instance().Targets {
		var err error

		conn, err := grpc.NewClient(address,
			grpc.WithTransportCredentials(insecure.NewCredentials()))

		if err != nil {
			return fmt.Errorf(
				"не удалось инициализировать grpc соединение к %s : %s",
				srv,
				err.Error(),
			)
		}

		a.grpcConn[srv] = conn
		closer.Add(conn.Close)
	}
	return nil
}

func (a *App) initHealthCheck(_ context.Context) error {
	a.healthCheck = healthcheck.NewHandler()

	a.healthCheck.AddStartupCheck("started", func() error {
		if atomic.LoadInt32(&a.started) != 0 {
			return nil
		}
		return fmt.Errorf("Приложение ещё не запущено")
	})

	// readiness - т.к. я уже проинициализировал все компоненты
	a.healthCheck.AddReadinessCheck("started", func() error {
		if atomic.LoadInt32(&a.started) != 0 {
			return nil
		}
		return fmt.Errorf("Приложение ещё не запущено")
	})

	a.healthCheck.AddReadinessCheck("termination", func() error {
		if atomic.LoadInt32(&a.terminated) == 0 {
			return nil
		}
		return fmt.Errorf("Приложение останавливается")
	})

	a.publicCloser.Add(func() error {
		slog.Info(
			"Получен сигнал остановки",
			"service",
			"review",
			"timeout",
			config.Instance().Graceful.Timeout,
		)

		atomic.StoreInt32(&a.terminated, 1)
		return nil
	})
	return nil
}

func (a *App) initPostgres(ctx context.Context) error {
	cfg := config.Instance()
	pool, err := postgres.Pool(ctx, cfg.PostgresDSN, cfg.Postgres)
	if err != nil {
		return fmt.Errorf("[POSTGRES] Не удалось инициализировать pool: %w", err)
	}
	a.pool = pool
	return nil
}

func (a *App) initStorage(context.Context) error {
	a.storage = storage.NewRegistry(a.pool)
	return nil
}

func (a *App) initUsecases(context.Context) error {
	a.usecases = usecase.NewRegistry(a.storage, a.outbox)
	return nil
}

// initTelemetry runs before instrumented transports and background workers.
func (a *App) initTelemetry(ctx context.Context) error {
	instance, err := telemetry.Init(ctx, config.Instance().Telemetry)
	if err != nil {
		return err
	}
	a.telemetry = instance
	return nil
}

// reviewUnaryInterceptors создаёт один limiter на сервер. Он получает gRPC-коды
// после ErrorInterceptor и измеряет обработку вместе с учебной задержкой.
func reviewUnaryInterceptors(cfg loadshedding.Config) []grpc.UnaryServerInterceptor {
	return []grpc.UnaryServerInterceptor{
		metrics.ReplyOrigin("review"),
		loadshedding.NewLoadShedding(cfg).UnaryServerInterceptor(),
		intercept.ErrorInterceptor(),
		intercept.DemoDelayInterceptor(),
	}
}

func (a *App) initMessageBus(_ context.Context) error {
	registry, err := messagebus.NewRegistry()
	if err != nil {
		return err
	}
	a.messageBus = registry
	return nil
}

func (a *App) initOutbox(ctx context.Context) error {
	cfg := config.Instance().Outbox
	a.outbox = outbox.NewOutbox(a.pool, cfg.Limits)
	handlerConfig := config.Instance().OutboxConfig(config.RatingEventsTopic)
	a.outbox.RegisterHandler(rating_events.NewHandler(a.messageBus.RatingEvents, handlerConfig.BatchSize))
	a.outboxWorker = worker.NewWorker(ctx, a.outbox.HandlePendingMessages,
		func(context.Context) time.Duration {
			return handlerConfig.Worker.Interval
		},
		func(context.Context) int {
			return handlerConfig.Worker.Concurrency
		},
	)

	return nil
}
