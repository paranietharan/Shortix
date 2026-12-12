package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"shortix-api/database/runner"
	"shortix-api/internal/config"
	"shortix-api/internal/handler"
	"shortix-api/internal/middleware"
	"shortix-api/internal/repository"
	"shortix-api/internal/router"
	"shortix-api/internal/service"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("failed to connect database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		logger.Error("database ping failed", "error", err)
		os.Exit(1)
	}

	if cfg.RunMigrations {
		migrationRunner := runner.MigrationRunner{
			SourceDir: "file://database/migrations",
			DBURL:     cfg.DatabaseURL,
		}
		if err := migrationRunner.Up(); err != nil {
			logger.Error("failed to run migrations", "error", err)
			os.Exit(1)
		}
	} else {
		logger.Info("skipping migrations as requested")
	}

	if cfg.RunSeed {
		seedRunner := runner.NewSeedRunner(db, cfg)
		if err := seedRunner.Run(ctx); err != nil {
			logger.Error("failed to run seeds", "error", err)
			os.Exit(1)
		}
	} else {
		logger.Info("skipping seeds as requested")
	}

	redisClient := redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})
	defer redisClient.Close()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		logger.Error("redis ping failed", "error", err)
		os.Exit(1)
	}

	userRepo := repository.NewPostgresUserRepository(db)
	sessionRepo := repository.NewPostgresSessionRepository(db)
	otpRepo := repository.NewRedisOTPRepository(redisClient)
	urlRepo := repository.NewURLRepository(db)
	clickRepo := repository.NewClickRepository(db)
	cacheRepo := repository.NewCacheRepository(redisClient)

	tokenManager := service.NewTokenManager(cfg.JWTSecret)
	emailSender := service.NewSMTPSender(cfg, logger)
	authService := service.NewAuthService(userRepo, sessionRepo, otpRepo, emailSender, tokenManager, cfg, logger)
	urlService := service.NewURLService(urlRepo, clickRepo, cacheRepo, cfg.BaseURL, logger)

	authHandler := handler.NewAuthHandler(authService)
	urlHandler := handler.NewURLHandler(urlService)
	healthHandler := handler.NewHealthHandler(db, redisClient, urlService)
	authMW := middleware.NewAuthMiddleware(tokenManager, sessionRepo)

	app := router.NewRouter(cfg, authHandler, urlHandler, healthHandler, authMW, redisClient, logger)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("starting HTTP server", "addr", srv.Addr, "env", cfg.AppEnv)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-shutdown:
		logger.Info("shutdown signal received", "signal", sig.String())
	case err := <-serverErr:
		logger.Error("server stopped unexpectedly", "error", err)
		urlService.Close()
		os.Exit(1)
	}

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful http shutdown failed", "error", err)
	}

	// Drain and flush any queued click analytics events before closing DB pool.
	urlService.Close()
	logger.Info("shutdown complete")
}
