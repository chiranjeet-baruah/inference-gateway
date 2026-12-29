package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	Addr            string
	ShutdownTimeout time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		Addr:            "127.0.0.1:8080",
		ShutdownTimeout: 10 * time.Second,
	}
	if addr := os.Getenv("GATEWAY_ADDR"); addr != "" {
		cfg.Addr = addr
	}
	if value := os.Getenv("SHUTDOWN_TIMEOUT"); value != "" {
		timeout, err := time.ParseDuration(value)
		if err != nil || timeout <= 0 {
			return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT must be a positive duration, got %q", value)
		}
		cfg.ShutdownTimeout = timeout
	}
	return cfg, nil
}
