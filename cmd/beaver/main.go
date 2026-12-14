package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kellanfan/beaver/internal/api"
	"github.com/kellanfan/beaver/internal/config"
	"github.com/kellanfan/beaver/internal/policy"
	"github.com/kellanfan/beaver/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		_, _ = os.Stderr.WriteString("config error: " + err.Error() + "\n")
		os.Exit(1)
	}

	engine := policy.NewOPA(cfg.OPAURL, cfg.OPAPolicyPath, cfg.OPATimeout)

	var auditStore api.AuditStore
	pg, pgErr := store.NewPgStore(cfg.PGDSN)
	if pgErr == nil {
		// Postgres may still be starting in compose; retry schema init briefly.
		var initErr error
		for attempt := 0; attempt < 15; attempt++ {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			initErr = pg.Init(ctx)
			cancel()
			if initErr == nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if initErr != nil {
			_, _ = os.Stderr.WriteString("postgres init warning: " + initErr.Error() + "\n")
		}
		auditStore = pg
	} else {
		_, _ = os.Stderr.WriteString("postgres warning: " + pgErr.Error() + "\n")
	}

	var quota api.QuotaReader
	redisQuota := store.NewRedisQuota(cfg.RedisAddr)
	quota = redisQuota

	srv := api.NewServer(cfg, engine, auditStore, quota)

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Run() }()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)

	select {
	case sig := <-sigCh:
		_, _ = os.Stderr.WriteString("received " + sig.String() + ", shutting down\n")
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			_, _ = os.Stderr.WriteString("server error: " + err.Error() + "\n")
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	if pg != nil {
		_ = pg.Close()
	}
	_ = redisQuota.Close()
}
