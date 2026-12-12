package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/config"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/grpcclient"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/handler"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/messaging"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/metrics"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/repository"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/service"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/webhook"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 1. PostgreSQL pool + embedded SQL migrations.
	poolCfg, err := pgxpool.ParseConfig(cfg.PostgresDSN())
	if err != nil {
		logger.Error("failed to parse postgres DSN", "error", err)
		os.Exit(1)
	}
	poolCfg.MaxConns = 25
	poolCfg.MinConns = 2

	dbPool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		logger.Error("failed to create postgres pool", "error", err)
		os.Exit(1)
	}
	defer dbPool.Close()

	migrateCtx, migrateCancel := context.WithTimeout(ctx, 15*time.Second)
	if err := repository.RunMigrations(migrateCtx, dbPool); err != nil {
		migrateCancel()
		logger.Error("failed to run database migrations", "error", err)
		os.Exit(1)
	}
	migrateCancel()

	// 2. Redis client.
	rdb := redis.NewClient(&redis.Options{
		Addr:         cfg.RedisAddr(),
		Password:     cfg.RedisPassword,
		DB:           cfg.RedisDB,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
	})
	defer func() {
		if closeErr := rdb.Close(); closeErr != nil {
			logger.Warn("failed to close redis client", "error", closeErr)
		}
	}()

	// 3. RabbitMQ topic exchange publisher.
	rmqPublisher, err := messaging.NewRabbitMQPublisher(cfg.RabbitMQURL(), cfg.RabbitMQExchange)
	if err != nil {
		logger.Error("failed to connect to rabbitmq", "error", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := rmqPublisher.Close(); closeErr != nil {
			logger.Warn("failed to close rabbitmq publisher", "error", closeErr)
		}
	}()

	// 4. Payment Service gRPC client.
	paymentClient, err := grpcclient.NewPaymentClient(cfg.PaymentGRPCAddr, cfg.PaymentGRPCTimeout)
	if err != nil {
		logger.Error("failed to initialize payment gRPC client", "error", err)
		os.Exit(1)
	}
	defer func() {
		if closeErr := paymentClient.Close(); closeErr != nil {
			logger.Warn("failed to close payment gRPC client", "error", closeErr)
		}
	}()

	// 5. Wire repositories, auth verifier, service, and HTTP router.
	ticketRepo := repository.NewPostgresTicketRepository(dbPool)
	checkinStore := repository.NewRedisCheckinStore(rdb)
	jwtVerifier := auth.NewVerifier(
		cfg.JWTIssuer,
		cfg.AuthPublicKeyURL,
		cfg.JWTPublicKeyPEM,
		cfg.JWTPublicKeyTTL,
		cfg.JWTPublicKeyTimout,
	)

	promMetrics := metrics.New()
	webhookDispatcher := webhook.NewDispatcher(cfg.WebhookAllowPrivateURLs, webhook.DefaultTimeout)

	ticketingSvc := service.NewTicketingService(
		ticketRepo,
		paymentClient,
		rmqPublisher,
		checkinStore,
		cfg.QRSigningSecret,
		logger,
	).WithMetrics(promMetrics).WithWebhookDispatcher(webhookDispatcher)

	httpHandler := handler.NewHandler(ticketingSvc, ticketRepo, checkinStore, rmqPublisher, logger)
	router := handler.NewRouter(httpHandler, jwtVerifier, promMetrics)

	// 6. Start RabbitMQ consumer for exhibitor.pass_requested (with graceful shutdown).
	passConsumer := messaging.NewExhibitorPassConsumer(
		messaging.ConsumerConfig{
			URL:        cfg.RabbitMQURL(),
			Exchange:   cfg.RabbitMQExchange,
			DLX:        cfg.RabbitMQDLX,
			Queue:      cfg.RabbitMQExhibitorQueue,
			DLQ:        cfg.RabbitMQExhibitorDLQ,
			RoutingKey: cfg.RabbitMQExhibitorRoutingKey,
			Prefetch:   10,
		},
		func(msgCtx context.Context, payload domain.ExhibitorPassRequestedEvent) error {
			ticket, alreadyExists, handleErr := ticketingSvc.HandleExhibitorPassRequested(msgCtx, payload)
			if handleErr != nil {
				return handleErr
			}
			logger.Info("processed exhibitor.pass_requested",
				"ticket_id", ticket.ID,
				"event_id", ticket.EventID,
				"pass_kind", payload.PassKind,
				"idempotent_replay", alreadyExists,
			)
			return nil
		},
		logger,
	)

	var consumerWG sync.WaitGroup
	consumerWG.Add(1)
	go func() {
		defer consumerWG.Done()
		passConsumer.Run(ctx)
	}()

	// 7. Start RabbitMQ outbound webhook consumer (ticket.issued, ticket.cancelled, checkin.recorded).
	webhookConsumer := messaging.NewWebhookConsumer(
		messaging.WebhookConsumerConfig{
			URL:      cfg.RabbitMQURL(),
			Exchange: cfg.RabbitMQExchange,
			DLX:      cfg.RabbitMQDLX,
			Queue:    cfg.RabbitMQWebhookQueue,
			DLQ:      cfg.RabbitMQWebhookDLQ,
			RoutingKeys: []string{
				service.RoutingKeyTicketIssued,
				service.RoutingKeyTicketCancelled,
				service.RoutingKeyCheckinRecorded,
			},
			Prefetch: 10,
		},
		func(msgCtx context.Context, eventID uuid.UUID, eventType string, rawBody []byte) error {
			return ticketingSvc.DispatchWebhookEvent(msgCtx, eventID, eventType, rawBody)
		},
		logger,
	)
	consumerWG.Add(1)
	go func() {
		defer consumerWG.Done()
		webhookConsumer.Run(ctx)
	}()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr(),
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("ticketing-service listening", "addr", cfg.HTTPAddr())
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case serveErr := <-errCh:
		stop()
		consumerWG.Wait()
		if serveErr != nil {
			logger.Error("http server failed", "error", serveErr)
			os.Exit(1)
		}
	case <-ctx.Done():
		logger.Info("shutting down ticketing-service...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if shutdownErr := srv.Shutdown(shutdownCtx); shutdownErr != nil {
			logger.Error("graceful shutdown failed", "error", shutdownErr)
		}
		consumerWG.Wait()
	}
}
