package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// ErrPIIFieldForbidden is returned when a request carries a field that may
// contain prompt text or PII. The API layer maps it to 400 with
// rejected_reason=pii_field_forbidden.
var ErrPIIFieldForbidden = errors.New("pii_field_forbidden")

var forbiddenFields = []string{"prompt", "messages", "text"}

var validTaskTypes = map[string]bool{
	"chat": true, "summarize": true, "code": true,
	"rag": true, "agent": true, "generate": true,
}
var validDataLevels = map[string]bool{
	"public": true, "internal": true, "confidential": true, "secret": true,
}
var validLatencySLAs = map[string]bool{
	"realtime": true, "interactive": true, "batch": true,
}

// Subject identifies the caller. Beaver never sees prompt content.
type Subject struct {
	UserID string `json:"user_id"`
	Dept   string `json:"dept"`
	Role   string `json:"role"`
}

// DecideRequest is the input contract. Field names are fixed by the spec.
type DecideRequest struct {
	Subject               Subject `json:"subject"`
	TaskType              string  `json:"task_type"`
	DataLevel             string  `json:"data_level"`
	ModelHint             string  `json:"model_hint"`
	BudgetLeft            float64 `json:"budget_left"`
	LatencySLA            string  `json:"latency_sla"`
	UsefulHint            string  `json:"useful_hint"`
	EgressAllowedBySource bool    `json:"egress_allowed_by_source"`
}

// UnmarshalJSON rejects any top-level field that could carry free text/PII.
func (r *DecideRequest) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("invalid JSON object: %w", err)
	}
	for _, f := range forbiddenFields {
		if _, present := raw[f]; present {
			return ErrPIIFieldForbidden
		}
	}
	type plain DecideRequest
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*r = DecideRequest(p)
	return nil
}

// ApplyDefaults fills the spec-defined default values.
func (r *DecideRequest) ApplyDefaults() {
	if strings.TrimSpace(r.DataLevel) == "" {
		r.DataLevel = "internal"
	}
	if strings.TrimSpace(r.LatencySLA) == "" {
		r.LatencySLA = "interactive"
	}
}

// Validate enforces section 3.1 of the spec.
func (r *DecideRequest) Validate() error {
	if strings.TrimSpace(r.Subject.UserID) == "" {
		return errors.New("subject.user_id is required")
	}
	if r.TaskType == "" {
		return errors.New("task_type is required")
	}
	if !validTaskTypes[r.TaskType] {
		return fmt.Errorf("task_type must be one of chat|summarize|code|rag|agent|generate")
	}
	if !validDataLevels[r.DataLevel] {
		return fmt.Errorf("data_level must be one of public|internal|confidential|secret")
	}
	if !validLatencySLAs[r.LatencySLA] {
		return fmt.Errorf("latency_sla must be one of realtime|interactive|batch")
	}
	if !isShortID(r.ModelHint) {
		return errors.New("model_hint must be a short identifier (<=64 chars, no whitespace)")
	}
	if !isShortID(r.UsefulHint) {
		return errors.New("useful_hint must be a short identifier (<=64 chars, no whitespace)")
	}
	return nil
}

func isShortID(s string) bool {
	if len(s) > 64 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// DecideResponse is the output contract. Field names are fixed by the spec.
type DecideResponse struct {
	Backend          string         `json:"backend"`
	Model            string         `json:"model"`
	AllowEgress      bool           `json:"allow_egress"`
	RedactFields     []string       `json:"redact_fields"`
	ReversibleRedact bool           `json:"reversible_redact"`
	TokenCap         int            `json:"token_cap"`
	AuditTags        map[string]any `json:"audit_tags"`
	Reason           string         `json:"reason"`
	DecisionID       string         `json:"decision_id"`
}

// ErrorEnvelope is the error contract.
type ErrorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		TraceID string `json:"trace_id"`
	} `json:"error"`
}

// AuditRecord is the database representation of a decision. It intentionally
// contains no request body / prompt fields.
type AuditRecord struct {
	DecisionID   string         `json:"decision_id"`
	CreatedAt    string         `json:"created_at"`
	UserID       string         `json:"user_id"`
	Dept         string         `json:"dept"`
	Role         string         `json:"role"`
	TaskType     string         `json:"task_type"`
	DataLevel    string         `json:"data_level"`
	LatencySLA   string         `json:"latency_sla"`
	Backend      string         `json:"backend"`
	Model        string         `json:"model"`
	AllowEgress  bool           `json:"allow_egress"`
	RedactFields []string       `json:"redact_fields"`
	TokenCap     int            `json:"token_cap"`
	Reason       string         `json:"reason"`
	AuditTags    map[string]any `json:"audit_tags"`
}
