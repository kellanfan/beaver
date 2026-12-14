package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/kellanfan/beaver/internal/config"
	"github.com/kellanfan/beaver/internal/model"
	"github.com/kellanfan/beaver/internal/policy"
	"github.com/kellanfan/beaver/internal/store"
)

// modelTokenCaps caps token_cap per model (<= model upper bound).
var modelTokenCaps = map[string]int{
	"qwen3:7b":     32768,
	"qwen3:14b":    32768,
	"gpt-4o-mini":  128000,
	"qwen3:32b":    32768,
	"qwen2.5:72b":  32768,
}

// fallbackResult is the conservative decision used when OPA is unavailable.
func fallbackResult(cfg config.Config) policy.Result {
	tags := map[string]any{"fallback": true}
	cap := cfg.DefaultTokenCap
	return policy.Result{
		Backend:      "local",
		Model:        "qwen3:7b",
		AllowEgress:  false,
		RedactFields: []string{"idcard", "phone", "bank_account", "email"},
		TokenCap:     cap,
		AuditTags:    tags,
		Reason:       "opa_unavailable -> safe default",
	}
}

func (s *Server) handleDecide(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	traceID := traceIDFrom(r.Context())

	var req model.DecideRequest
	if err := decodeBody(r, &req); err != nil {
		if errors.Is(err, model.ErrPIIFieldForbidden) {
			s.recordRejected(r, err.Error())
			writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "pii_field_forbidden")
			return
		}
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", "invalid request body: "+err.Error())
		return
	}
	req.ApplyDefaults()
	if err := req.Validate(); err != nil {
		writeError(w, r, http.StatusBadRequest, "BAD_REQUEST", err.Error())
		return
	}

	decisionID := uuid.NewString()
	resp, err := s.decide(r.Context(), req, decisionID, traceID)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "policy engine unavailable")
		return
	}

	// Async audit write, never blocks the response.
	if s.audit != nil {
		s.enqueueAudit(model.AuditRecord{
			DecisionID:   decisionID,
			CreatedAt:    time.Now().UTC().Format(time.RFC3339Nano),
			UserID:       req.Subject.UserID,
			Dept:         req.Subject.Dept,
			Role:         req.Subject.Role,
			TaskType:     req.TaskType,
			DataLevel:    req.DataLevel,
			LatencySLA:   req.LatencySLA,
			Backend:      resp.Backend,
			Model:        resp.Model,
			AllowEgress:  resp.AllowEgress,
			RedactFields: resp.RedactFields,
			TokenCap:     resp.TokenCap,
			Reason:       resp.Reason,
			AuditTags:    resp.AuditTags,
		})
	}

	s.logger.Info("decision", map[string]any{
		"decision_id": decisionID,
		"latency_ms":  float64(time.Since(start).Microseconds()) / 1000.0,
		"backend":     resp.Backend,
	})
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) decide(ctx context.Context, req model.DecideRequest, decisionID, traceID string) (model.DecideResponse, error) {
	input := map[string]any{
		"subject": map[string]any{
			"user_id": req.Subject.UserID,
			"dept":    req.Subject.Dept,
			"role":    req.Subject.Role,
		},
		"task_type":                req.TaskType,
		"data_level":               req.DataLevel,
		"model_hint":               req.ModelHint,
		"budget_left":              req.BudgetLeft,
		"latency_sla":              req.LatencySLA,
		"useful_hint":              req.UsefulHint,
		"egress_allowed_by_source": req.EgressAllowedBySource,
	}

	// Quota check: if today's usage reached the department limit, force budget_left=0.
	if s.quota != nil && req.Subject.Dept != "" {
		used, err := s.quota.GetUsed(ctx, store.QuotaKey(req.Subject.Dept, time.Now()))
		if err == nil && used >= s.cfg.DeptDailyTokenLimit {
			input["budget_left"] = float64(0)
		} else if err != nil {
			s.logger.Warn("quota check failed", map[string]any{"decision_id": decisionID, "error": err.Error()})
		}
	}

	policyCtx, cancel := context.WithTimeout(ctx, s.cfg.OPATimeout)
	result, err := s.engine.Evaluate(policyCtx, input)
	cancel()
	if err != nil {
		s.logger.Warn("policy evaluation failed", map[string]any{
			"decision_id": decisionID, "trace_id": traceID, "error": err.Error(),
		})
		if s.cfg.FailMode == "closed" {
			return model.DecideResponse{}, err
		}
		result = fallbackResult(s.cfg)
	}

	resp := normalize(result, req, s.cfg.DefaultTokenCap)
	resp.DecisionID = decisionID
	if resp.AuditTags == nil {
		resp.AuditTags = map[string]any{}
	}
	if req.Subject.Dept != "" {
		resp.AuditTags["dept"] = req.Subject.Dept
	}
	return resp, nil
}

// enqueueAudit queues a record; if the buffer is full it logs and drops
// (bypass semantics: audit must never block the decision path).
func (s *Server) enqueueAudit(r model.AuditRecord) {
	select {
	case s.writeCh <- r:
	default:
		s.logger.Warn("audit queue full, dropped", map[string]any{"decision_id": r.DecisionID})
	}
}

// recordRejected stores a minimal audit record for a rejected (PII) request.
func (s *Server) recordRejected(r *http.Request, reason string) {
	if s.audit == nil {
		return
	}
	s.enqueueAudit(model.AuditRecord{
		DecisionID:   uuid.NewString(),
		CreatedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		TaskType:     "unknown",
		DataLevel:    "internal",
		Backend:      "local",
		RedactFields: []string{},
		TokenCap:     s.cfg.DefaultTokenCap,
		Reason:       "rejected",
		AuditTags:    map[string]any{"rejected_reason": reason},
	})
}

// normalize enforces section 5.3 compliance rewrites and token-cap bounds.
func normalize(res policy.Result, req model.DecideRequest, defaultCap int) model.DecideResponse {
	reason := res.Reason
	appendReason := func(rule string) {
		if reason != "" {
			reason += "; normalized:" + rule
		} else {
			reason = "normalized:" + rule
		}
	}

	backend := res.Backend
	allowEgress := res.AllowEgress
	tokenCap := res.TokenCap
	fields := append([]string(nil), res.RedactFields...)
	if fields == nil {
		fields = []string{}
	}

	if backend == "cloud" && !allowEgress {
		backend = "local"
		appendReason("cloud_no_egress")
	}
	if req.DataLevel == "secret" {
		if backend != "local" || allowEgress {
			appendReason("secret_local_only")
		}
		backend = "local"
		allowEgress = false
	}
	if backend == "local" && allowEgress {
		allowEgress = false
		appendReason("local_no_egress")
	}
	// Agent tasks always get a conservative 2048 token cap (case 4), regardless
	// of which backend the policy selected.
	if req.TaskType == "agent" && tokenCap > 2048 {
		tokenCap = 2048
		appendReason("agent_token_cap")
	}

	modelName := res.Model
	if modelName == "" {
		if backend == "cloud" {
			modelName = "gpt-4o-mini"
		} else if req.TaskType == "chat" {
			modelName = "qwen3:7b"
		} else {
			modelName = "qwen3:14b"
		}
		appendReason("model_default")
	}

	if tokenCap <= 0 {
		tokenCap = defaultCap
		appendReason("token_cap_default")
	}
	if cap, ok := modelTokenCaps[modelName]; ok && tokenCap > cap {
		tokenCap = cap
		appendReason("token_cap_model_bound")
	}

	tags := res.AuditTags
	if tags == nil {
		tags = map[string]any{}
	}

	return model.DecideResponse{
		Backend:          backend,
		Model:            modelName,
		AllowEgress:      allowEgress,
		RedactFields:     fields,
		ReversibleRedact: res.ReversibleRedact,
		TokenCap:         tokenCap,
		AuditTags:        tags,
		Reason:           reason,
	}
}
