package server

import (
	"fmt"
	"runtime/debug"
	"strconv"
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

// EnvMemoryLimit is the memory the process may use before it is killed, in
// bytes. The chart sets it to the limit of the container.
const EnvMemoryLimit = "HADRON_MEMORY_LIMIT"

// LimitMemory has the garbage collector run more often when the process nears
// three quarters of EnvMemoryLimit, so that garbage does not fill the container.
// The rest is for what the collector does not count. It does nothing when the
// limit is not set, or when GOMEMLIMIT is, which Go reads itself. getenv is
// os.Getenv.
func LimitMemory(getenv func(string) string) error {
	value := getenv(EnvMemoryLimit)
	if value == "" || getenv("GOMEMLIMIT") != "" {
		return nil
	}
	limit, err := strconv.ParseInt(value, 10, 64)
	if err != nil || limit <= 0 {
		return fmt.Errorf("%s %q is not a number of bytes", EnvMemoryLimit, value)
	}
	debug.SetMemoryLimit(limit / 4 * 3)
	return nil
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
