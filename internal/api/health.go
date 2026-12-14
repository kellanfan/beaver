package api

import (
	"context"
	"net/http"
	"time"
)

// handleHealthz is a liveness probe: always OK while the process is up.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

// handleReadyz checks optional backends but never fails in open (bypass) mode.
func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
	defer cancel()
	checks := map[string]string{}
	ready := true
	if s.audit != nil {
		if p, ok := s.audit.(interface{ Ping(context.Context) error }); ok {
			if err := p.Ping(ctx); err != nil {
				checks["postgres"] = "unavailable"
				ready = false
			} else {
				checks["postgres"] = "ok"
			}
		}
	}
	if s.quota != nil {
		if p, ok := s.quota.(interface{ Ping(context.Context) error }); ok {
			if err := p.Ping(ctx); err != nil {
				checks["redis"] = "unavailable"
				ready = false
			} else {
				checks["redis"] = "ok"
			}
		}
	}
	status := http.StatusOK
	state := "ready"
	if !ready {
		status = http.StatusServiceUnavailable
		state = "not_ready"
	}
	writeJSON(w, status, map[string]any{"status": state, "checks": checks})
}
