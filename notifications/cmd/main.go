package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/BoaglioFranco/casita/notifications/internal/auth"
	"github.com/BoaglioFranco/casita/notifications/internal/consumer"
	"github.com/BoaglioFranco/casita/notifications/internal/database"
	"github.com/BoaglioFranco/casita/notifications/internal/migrations"
	"github.com/BoaglioFranco/casita/notifications/internal/scheduling"
	"github.com/BoaglioFranco/casita/notifications/internal/subscriptions"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "notifications")

	vapidSubscriber := strings.TrimSpace(os.Getenv("VAPID_SUBSCRIBER"))
	if vapidSubscriber == "" {
		logger.Error("VAPID_SUBSCRIBER is required")
		os.Exit(1)
	}

	requireAuth, err := auth.NewMiddleware(os.Getenv("S2S_TOKEN"))
	if err != nil {
		logger.Error("failed to initialize authentication", "error", err)
		os.Exit(1)
	}

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		logger.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	var kafkaBrokers []string
	for _, broker := range strings.Split(os.Getenv("KAFKA_BROKERS"), ",") {
		if broker = strings.TrimSpace(broker); broker != "" {
			kafkaBrokers = append(kafkaBrokers, broker)
		}
	}
	if len(kafkaBrokers) == 0 {
		logger.Error("KAFKA_BROKERS is required")
		os.Exit(1)
	}

	db, err := database.New(context.Background(), databaseURL)
	if err != nil {
		logger.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := migrations.Up(databaseURL); err != nil {
		logger.Error("failed to migrate database", "error", err)
		os.Exit(1)
	}

	gormDB, err := gorm.Open(postgres.Open(databaseURL), &gorm.Config{})
	if err != nil {
		logger.Error("failed to initialize GORM", "error", err)
		os.Exit(1)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		logger.Error("failed to get GORM connection pool", "error", err)
		os.Exit(1)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	service := subscriptions.NewNotificationService(
		db,
		os.Getenv("VAPID_PUBLIC_KEY"),
		os.Getenv("VAPID_PRIVATE_KEY"),
		vapidSubscriber,
	)

	scheduleService := scheduling.NewScheduleService(gormDB, logger)

	schedulerDone := make(chan struct{})
	go func() {
		defer close(schedulerDone)
		scheduling.Run(ctx, gormDB, logger, scheduleService, service)
	}()

	consumerDone := make(chan struct{})
	go func() {
		defer close(consumerDone)
		consumer.Run(ctx, kafkaBrokers, logger, scheduleService)
	}()

	router := gin.Default()

	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	service.SetupPublicNotificationRoutes(router)
	internalRoutes := router.Group("/")
	internalRoutes.Use(requireAuth)
	service.SetupNotificationRoutes(internalRoutes)

	port := os.Getenv("PORT")
	if port == "" {
		port = "2346"
	}

	server := &http.Server{
		Addr:    ":" + port,
		Handler: router,
	}
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("notifications server failed", "error", err)
			os.Exit(1)
		}
	}
	// Cancel the scheduler and the consumer, and restore normal signal handling for a second signal.
	stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Error("failed to shut down notifications server", "error", err)
		os.Exit(1)
	}

	select {
	case <-schedulerDone:
	case <-shutdownCtx.Done():
		logger.Error("scheduler shutdown timed out", "error", shutdownCtx.Err())
		os.Exit(1)
	}

	select {
	case <-consumerDone:
	case <-shutdownCtx.Done():
		logger.Error("consumer shutdown timed out", "error", shutdownCtx.Err())
		os.Exit(1)
	}
}
