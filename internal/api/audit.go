package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/kellanfan/beaver/internal/store"
)

// handleAudit implements GET /v1/audit. Only decision summaries are returned;
// request bodies are never stored or exposed.
func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.QueryFilters{
		UserID:     q.Get("user_id"),
		Dept:       q.Get("dept"),
		DecisionID: q.Get("decision_id"),
		From:       q.Get("from"),
		To:         q.Get("to"),
		Limit:      100,
	}
	if raw := q.Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			f.Limit = n
		}
	}
	for _, k := range []string{"from", "to"} {
		if v := q.Get(k); v != "" {
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", k+" must be RFC3339")
				return
			}
		}
	}
	if s.audit == nil {
		writeError(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "audit store unavailable")
		return
	}
	records, err := s.audit.Query(r.Context(), f)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "audit query failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total":   len(records),
		"records": records,
	})
}
