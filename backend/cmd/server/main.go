package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/aoc116/xiagaoxiagmu/backend/internal/bootstrap"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/config"
	"github.com/aoc116/xiagaoxiagmu/backend/internal/database"
	"github.com/aoc116/xiagaoxiagmu/backend/pkg/logger"
)

var (
	version = "0.1.0"
	commit  = "development"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "application startup failed: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	appLogger := logger.New(cfg.Logging)

	appLogger.Info(
		"starting application",
		"name", cfg.App.Name,
		"version", version,
		"environment", cfg.App.Environment,
	)

	db, err := database.Open(cfg.Database)
	if err != nil {
		return fmt.Errorf("initialize database: %w", err)
	}

	defer func() {
		if err := database.Close(db); err != nil {
			appLogger.Error("close database failed", "error", err)
		}
	}()

	if autoMigrateEnabled() {
		migrationContext, migrationCancel := context.WithTimeout(
			context.Background(),
			2*time.Minute,
		)

		err = database.Migrate(
			migrationContext,
			db,
			cfg.Migration.Directory,
		)

		migrationCancel()

		if err != nil {
			return fmt.Errorf("database migration failed: %w", err)
		}

		appLogger.Info("database migrations completed")
	} else {
		appLogger.Info("database migrations skipped by configuration")
	}

	server, err := bootstrap.NewServer(
		cfg,
		db,
		appLogger,
		version,
		commit,
	)
	if err != nil {
		return fmt.Errorf("initialize application services: %w", err)
	}

	defer server.Close()

	httpServer := server.HTTPServer()

	serverErrors := make(chan error, 1)

	go func() {
		appLogger.Info(
			"http server listening",
			"address", httpServer.Addr,
		)

		err := httpServer.ListenAndServe()

		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
			return
		}

		serverErrors <- nil
	}()

	signalContext, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)

	defer stop()

	select {
	case err := <-serverErrors:
		if err != nil {
			return fmt.Errorf("HTTP server failed: %w", err)
		}

		return nil

	case <-signalContext.Done():
		appLogger.Info("shutdown signal received")
	}

	shutdownContext, cancel := context.WithTimeout(
		context.Background(),
		cfg.Server.ShutdownTimeout,
	)

	defer cancel()

	if err := httpServer.Shutdown(shutdownContext); err != nil {
		appLogger.Error("graceful shutdown failed", "error", err)

		if closeErr := httpServer.Close(); closeErr != nil {
			appLogger.Error("force close failed", "error", closeErr)
		}

		return fmt.Errorf("shutdown HTTP server: %w", err)
	}

	appLogger.Info("application stopped successfully")

	return nil
}

func autoMigrateEnabled() bool {
	for _, key := range []string{"DATABASE_AUTO_MIGRATE", "DB_AUTO_MIGRATE", "AUTO_MIGRATE"} {
		value, exists := os.LookupEnv(key)
		if !exists {
			continue
		}

		switch strings.ToLower(strings.TrimSpace(value)) {
		case "0", "false", "no", "off":
			return false
		}
	}

	return true
}
