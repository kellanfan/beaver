package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime configuration. Every field maps to a BEAVER_* env var.
type Config struct {
	ListenAddr          string
	OPAURL              string
	OPAPolicyPath       string
	OPATimeout          time.Duration
	PGDSN               string
	RedisAddr           string
	DefaultTokenCap     int
	FailMode            string // "open" | "closed"
	LogLevel            string
	DeptDailyTokenLimit int64 // tokens per department per day before budget_left is forced to 0
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func envInt(key string, def int) (int, error) {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer: %w", key, err)
	}
	return n, nil
}

// Load parses environment variables into a Config.
func Load() (Config, error) {
	timeoutMS, err := envInt("BEAVER_OPA_TIMEOUT_MS", 800)
	if err != nil {
		return Config{}, err
	}
	tokenCap, err := envInt("BEAVER_DEFAULT_TOKEN_CAP", 4096)
	if err != nil {
		return Config{}, err
	}
	deptLimit, err := envInt("BEAVER_DEPT_DAILY_TOKEN_LIMIT", 100000000)
	if err != nil {
		return Config{}, err
	}

	c := Config{
		ListenAddr:          env("BEAVER_LISTEN_ADDR", ":8080"),
		OPAURL:              env("BEAVER_OPA_URL", "http://opa:8181"),
		OPAPolicyPath:       env("BEAVER_OPA_POLICY_PATH", "data/beaver/decide"),
		OPATimeout:          time.Duration(timeoutMS) * time.Millisecond,
		PGDSN:               env("BEAVER_PG_DSN", ""),
		RedisAddr:           env("BEAVER_REDIS_ADDR", "redis:6379"),
		DefaultTokenCap:     tokenCap,
		FailMode:            env("BEAVER_FAIL_MODE", "open"),
		LogLevel:            env("BEAVER_LOG_LEVEL", "info"),
		DeptDailyTokenLimit: int64(deptLimit),
	}
	if c.FailMode != "open" && c.FailMode != "closed" && c.FailMode != "" {
		return Config{}, fmt.Errorf("BEAVER_FAIL_MODE must be open|closed, got %q", c.FailMode)
	}
	if c.DefaultTokenCap <= 0 {
		return Config{}, fmt.Errorf("BEAVER_DEFAULT_TOKEN_CAP must be > 0")
	}
	return c, nil
}
