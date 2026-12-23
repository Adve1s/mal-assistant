package main

import (
	"fmt"
	"net"
)

type config struct {
	listenAddr string
}

// loadConfig reads environment variables through getenv, so tests can pass their own.
func loadConfig(getenv func(string) string) (config, error) {
	cfg := config{listenAddr: getenv("LISTEN_ADDR")}
	if cfg.listenAddr == "" {
		cfg.listenAddr = ":8080"
	}
	if _, _, err := net.SplitHostPort(cfg.listenAddr); err != nil {
		return config{}, fmt.Errorf("LISTEN_ADDR must look like :8080 or 127.0.0.1:8080: %w", err)
	}
	return cfg, nil
}
