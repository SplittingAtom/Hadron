package server

import (
	"fmt"
	"time"
)

// ConfigFromEnv builds the configuration `hadron serve` uses from its
// environment: PORT (default 18881), SHUTDOWN_DRAIN and SHUTDOWN_TIMEOUT
// (Go durations such as 5s; 0 is allowed). getenv is os.Getenv.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	port := getenv("PORT")
	if port == "" {
		port = "18881"
	}
	drain, err := durationEnv(getenv, "SHUTDOWN_DRAIN", DefaultDrain)
	if err != nil {
		return Config{}, err
	}
	timeout, err := durationEnv(getenv, "SHUTDOWN_TIMEOUT", DefaultShutdownTimeout)
	if err != nil {
		return Config{}, err
	}
	return Config{Addr: ":" + port, Drain: drain, ShutdownTimeout: timeout}, nil
}

// durationEnv reads a duration that may be zero but not negative.
func durationEnv(getenv func(string) string, name string, fallback time.Duration) (time.Duration, error) {
	value := getenv(name)
	if value == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%s %q is not a duration such as 5s or 1m", name, value)
	}
	return d, nil
}
