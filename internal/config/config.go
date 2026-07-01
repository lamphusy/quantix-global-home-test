package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	DatabaseURL  string
	HTTPAddr     string
	PollInterval time.Duration
	BatchSize    int
	HoldDuration time.Duration
}

func Load() (Config, error) {
	c := Config{
		DatabaseURL: os.Getenv("DATABASE_URL"),
		HTTPAddr:    env("HTTP_ADDR", ":8080"),
	}
	var err error
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	if c.PollInterval, err = time.ParseDuration(env("WORKER_POLL_INTERVAL", "1s")); err != nil {
		return c, fmt.Errorf("WORKER_POLL_INTERVAL: %w", err)
	}
	if c.HoldDuration, err = time.ParseDuration(env("BOOKING_HOLD_DURATION", "15m")); err != nil {
		return c, fmt.Errorf("BOOKING_HOLD_DURATION: %w", err)
	}
	if c.BatchSize, err = strconv.Atoi(env("WORKER_BATCH_SIZE", "50")); err != nil || c.BatchSize <= 0 {
		return c, fmt.Errorf("WORKER_BATCH_SIZE must be a positive integer")
	}
	return c, nil
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
