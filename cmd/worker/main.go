package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sylam/quantix-global-home-test/internal/config"
	"github.com/sylam/quantix-global-home-test/internal/postgres"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("configuration", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("connect database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	store := postgres.New(pool)
	ticker := time.NewTicker(cfg.PollInterval)
	defer ticker.Stop()
	log.Info("worker started", "poll_interval", cfg.PollInterval, "batch_size", cfg.BatchSize)
	for {
		if jobs, err := store.ProcessPaymentJobs(ctx, cfg.BatchSize); err != nil && ctx.Err() == nil {
			log.Error("process payment jobs", "error", err)
		} else if jobs > 0 {
			log.Info("payment requests simulated", "count", jobs)
		}
		if expired, err := store.ExpireBookings(ctx, cfg.BatchSize); err != nil && ctx.Err() == nil {
			log.Error("expire bookings", "error", err)
		} else if expired > 0 {
			log.Info("bookings expired", "count", expired)
		}
		select {
		case <-ctx.Done():
			log.Info("worker stopped")
			return
		case <-ticker.C:
		}
	}
}
