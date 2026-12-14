package policy

import "context"

// Result is the normalized policy output (before decision_id is attached).
type Result struct {
	Backend          string         `json:"backend"`
	Model            string         `json:"model"`
	AllowEgress      bool           `json:"allow_egress"`
	RedactFields     []string       `json:"redact_fields"`
	ReversibleRedact bool           `json:"reversible_redact"`
	TokenCap         int            `json:"token_cap"`
	AuditTags        map[string]any `json:"audit_tags"`
	Reason           string         `json:"reason"`
}

// Engine is the policy evaluation abstraction.
// A future ext-authz implementation (v0.2) only needs to satisfy this interface.
type Engine interface {
	Evaluate(ctx context.Context, input map[string]any) (Result, error)
}
