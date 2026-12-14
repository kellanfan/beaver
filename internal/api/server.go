package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/kellanfan/beaver/internal/config"
	"github.com/kellanfan/beaver/internal/model"
	"github.com/kellanfan/beaver/internal/policy"
	"github.com/kellanfan/beaver/internal/store"
)

// AuditStore is the persistence dependency of the API (mockable in tests).
type AuditStore interface {
	Insert(ctx context.Context, r model.AuditRecord) error
	Query(ctx context.Context, f store.QueryFilters) ([]model.AuditRecord, error)
}

// QuotaReader is the quota dependency of the API (mockable in tests).
type QuotaReader interface {
	GetUsed(ctx context.Context, key string) (int64, error)
}

// Server wires HTTP handlers to policy and storage.
type Server struct {
	cfg        config.Config
	engine     policy.Engine
	audit      AuditStore
	quota      QuotaReader
	logger     *Logger
	httpServer *http.Server

	writeCh chan model.AuditRecord
	writerWg sync.WaitGroup
	inFlight sync.WaitGroup
	stopOnce sync.Once
}

// NewServer constructs a Server and starts the async audit writer.
func NewServer(cfg config.Config, engine policy.Engine, audit AuditStore, quota QuotaReader) *Server {
	s := &Server{
		cfg:     cfg,
		engine:  engine,
		audit:   audit,
		quota:   quota,
		logger:  NewLogger(cfg.LogLevel, os.Stdout),
		writeCh: make(chan model.AuditRecord, 4096),
	}
	s.writerWg.Add(1)
	go s.auditWriter()
	s.httpServer = &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return s
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/decide", s.handleDecide)
	mux.HandleFunc("GET /v1/audit", s.handleAudit)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /readyz", s.handleReadyz)
	return s.loggingMiddleware(mux)
}

// Handler returns the root HTTP handler (useful for tests).
func (s *Server) Handler() http.Handler { return s.routes() }

// Run starts serving. It blocks until the server stops.
func (s *Server) Run() error {
	s.logger.Info("beaverd listening", map[string]any{"addr": s.cfg.ListenAddr})
	return s.httpServer.ListenAndServe()
}

// Shutdown stops accepting new requests and flushes pending audit writes.
// It returns within ~2s regardless of backend health.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.httpServer.Shutdown(ctx)
	s.inFlight.Wait()
	s.stopOnce.Do(func() { close(s.writeCh) })

	flushCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { s.writerWg.Wait(); close(done) }()
	select {
	case <-done:
	case <-flushCtx.Done():
		s.logger.Warn("audit flush timed out", nil)
	}
	return err
}

func (s *Server) auditWriter() {
	defer s.writerWg.Done()
	for r := range s.writeCh {
		ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		if err := s.audit.Insert(ctx, r); err != nil {
			s.logger.Warn("audit insert failed", map[string]any{
				"decision_id": r.DecisionID, "error": err.Error(),
			})
		}
		cancel()
	}
}

func (s *Server) loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		traceID := newTraceID()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		ctx := context.WithValue(r.Context(), ctxKeyTraceID, traceID)
		s.inFlight.Add(1)
		defer s.inFlight.Done()
		next.ServeHTTP(rec, r.WithContext(ctx))
		s.logger.Log("info", "http_request", map[string]any{
			"trace_id": traceID,
			"method":   r.Method,
			"path":     r.URL.Path,
			"status":   rec.status,
			"latency_ms": float64(time.Since(start).Microseconds()) / 1000.0,
		})
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (w *statusRecorder) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

type ctxKey string

const ctxKeyTraceID ctxKey = "trace_id"

func traceIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyTraceID).(string); ok {
		return v
	}
	return ""
}

func newTraceID() string {
	return uuid.NewString()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	var e model.ErrorEnvelope
	e.Error.Code = code
	e.Error.Message = message
	e.Error.TraceID = traceIDFrom(r.Context())
	writeJSON(w, status, e)
}

func decodeBody(r *http.Request, dst any) error {
	body := http.MaxBytesReader(nil, r.Body, 1<<20)
	defer body.Close()
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	// Reject trailing JSON values.
	var extra io.Reader
	if err := dec.Decode(&extra); err == nil {
		return &json.SyntaxError{Offset: 0}
	}
	return nil
}

// Logger writes structured JSON logs: ts, level, msg, decision_id, latency_ms.
type Logger struct {
	mu    sync.Mutex
	w     io.Writer
	level int
}

var levels = map[string]int{"debug": 0, "info": 1, "warn": 2, "error": 3}

// NewLogger builds a JSON logger at the given level.
func NewLogger(level string, w io.Writer) *Logger {
	if w == nil {
		w = os.Stdout
	}
	return &Logger{w: w, level: levels[level]}
}

// Log emits a structured log line.
func (l *Logger) Log(level, msg string, fields map[string]any) {
	if levels[level] < l.level {
		return
	}
	entry := map[string]any{
		"ts":    time.Now().UTC().Format(time.RFC3339Nano),
		"level": level,
		"msg":   msg,
	}
	for k, v := range fields {
		entry[k] = v
	}
	if _, ok := entry["decision_id"]; !ok {
		entry["decision_id"] = ""
	}
	if _, ok := entry["latency_ms"]; !ok {
		entry["latency_ms"] = 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = json.NewEncoder(l.w).Encode(entry)
}

func (l *Logger) Info(msg string, fields map[string]any)  { l.Log("info", msg, fields) }
func (l *Logger) Warn(msg string, fields map[string]any)  { l.Log("warn", msg, fields) }
func (l *Logger) Error(msg string, fields map[string]any) { l.Log("error", msg, fields) }

