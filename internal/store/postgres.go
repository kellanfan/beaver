package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/kellanfan/beaver/internal/model"
)

// PgStore persists decision audit records.
type PgStore struct {
	db *sql.DB
}

// NewPgStore opens a database handle. It does not fail if the server is
// unreachable; Init will surface that error and sidecar mode can continue.
func NewPgStore(dsn string) (*PgStore, error) {
	if dsn == "" {
		return nil, fmt.Errorf("BEAVER_PG_DSN is required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	return &PgStore{db: db}, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS decisions (
	decision_id UUID PRIMARY KEY,
	created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
	user_id TEXT,
	dept TEXT,
	role TEXT,
	task_type TEXT NOT NULL,
	data_level TEXT NOT NULL,
	latency_sla TEXT,
	backend TEXT NOT NULL,
	model TEXT,
	allow_egress BOOLEAN NOT NULL,
	redact_fields TEXT[] NOT NULL DEFAULT '{}',
	token_cap INTEGER NOT NULL,
	reason TEXT,
	audit_tags JSONB NOT NULL DEFAULT '{}'
);
CREATE INDEX IF NOT EXISTS idx_decisions_dept_time ON decisions(dept, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_decisions_user_time ON decisions(user_id, created_at DESC);
`

// Init creates the schema idempotently.
func (s *PgStore) Init(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, schema)
	if err != nil {
		return fmt.Errorf("init postgres schema: %w", err)
	}
	return nil
}

// Insert writes one audit record.
func (s *PgStore) Insert(ctx context.Context, r model.AuditRecord) error {
	tags, err := json.Marshal(r.AuditTags)
	if err != nil {
		return fmt.Errorf("marshal audit_tags: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO decisions
			(decision_id, created_at, user_id, dept, role, task_type, data_level,
			 latency_sla, backend, model, allow_egress, redact_fields, token_cap, reason, audit_tags)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		ON CONFLICT (decision_id) DO NOTHING`,
		r.DecisionID,
		nullableTime(r.CreatedAt),
		nullableString(r.UserID),
		nullableString(r.Dept),
		nullableString(r.Role),
		r.TaskType,
		r.DataLevel,
		nullableString(r.LatencySLA),
		r.Backend,
		nullableString(r.Model),
		r.AllowEgress,
		pq.Array(r.RedactFields),
		r.TokenCap,
		nullableString(r.Reason),
		string(tags),
	)
	if err != nil {
		return fmt.Errorf("insert decision: %w", err)
	}
	return nil
}

// QueryFilters narrows an audit query. Empty fields are ignored.
type QueryFilters struct {
	UserID     string
	Dept       string
	DecisionID string
	From       string
	To         string
	Limit      int
}

// Query returns decision summaries ordered by created_at DESC. It never
// returns request bodies (they are not stored).
func (s *PgStore) Query(ctx context.Context, f QueryFilters) ([]model.AuditRecord, error) {
	q := `SELECT decision_id, created_at, COALESCE(user_id,''), COALESCE(dept,''),
		COALESCE(role,''), task_type, data_level, COALESCE(latency_sla,''),
		backend, COALESCE(model,''), allow_egress, redact_fields, token_cap,
		COALESCE(reason,''), audit_tags
		FROM decisions WHERE 1=1`
	args := []any{}
	add := func(clause string, v any) {
		args = append(args, v)
		q += fmt.Sprintf(" AND %s $%d", clause, len(args))
	}
	if f.DecisionID != "" {
		add("decision_id =", f.DecisionID)
	}
	if f.UserID != "" {
		add("user_id =", f.UserID)
	}
	if f.Dept != "" {
		add("dept =", f.Dept)
	}
	if f.From != "" {
		add("created_at >=", f.From)
	}
	if f.To != "" {
		add("created_at <=", f.To)
	}
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	q += " ORDER BY created_at DESC LIMIT $" + fmt.Sprintf("%d", len(args)+1)
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query decisions: %w", err)
	}
	defer rows.Close()

	out := []model.AuditRecord{}
	for rows.Next() {
		var r model.AuditRecord
		var created time.Time
		var fields []string
		var tags []byte
		if err := rows.Scan(
			&r.DecisionID, &created, &r.UserID, &r.Dept, &r.Role,
			&r.TaskType, &r.DataLevel, &r.LatencySLA, &r.Backend, &r.Model,
			&r.AllowEgress, pq.Array(&fields), &r.TokenCap, &r.Reason, &tags,
		); err != nil {
			return nil, fmt.Errorf("scan decision: %w", err)
		}
		r.CreatedAt = created.UTC().Format(time.RFC3339Nano)
		r.RedactFields = fields
		if len(tags) > 0 {
			_ = json.Unmarshal(tags, &r.AuditTags)
		}
		if r.AuditTags == nil {
			r.AuditTags = map[string]any{}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// Ping checks connectivity.
func (s *PgStore) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

// Close releases the handle.
func (s *PgStore) Close() error { return s.db.Close() }

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullableTime(s string) any {
	if s == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	return nil
}
