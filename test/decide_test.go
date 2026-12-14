package test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kellanfan/beaver/internal/api"
	"github.com/kellanfan/beaver/internal/config"
	"github.com/kellanfan/beaver/internal/model"
	"github.com/kellanfan/beaver/internal/policy"
	"github.com/kellanfan/beaver/internal/store"
)

// --- fakes -----------------------------------------------------------------

type fakeEngine struct {
	result policy.Result
	err    error
}

func (f *fakeEngine) Evaluate(context.Context, map[string]any) (policy.Result, error) {
	return f.result, f.err
}

type fakeAudit struct {
	mu      sync.Mutex
	records []model.AuditRecord
}

func (f *fakeAudit) Insert(_ context.Context, r model.AuditRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records = append(f.records, r)
	return nil
}
func (f *fakeAudit) Query(_ context.Context, flt store.QueryFilters) ([]model.AuditRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []model.AuditRecord{}
	for _, r := range f.records {
		if flt.DecisionID != "" && r.DecisionID != flt.DecisionID {
			continue
		}
		if flt.UserID != "" && r.UserID != flt.UserID {
			continue
		}
		if flt.Dept != "" && r.Dept != flt.Dept {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

type fakeQuota struct{ err error }

func (f *fakeQuota) GetUsed(context.Context, string) (int64, error) { return 0, f.err }

func defaultCfg(mode string) config.Config {
	return config.Config{
		ListenAddr:          ":0",
		OPATimeout:          800 * time.Millisecond,
		DefaultTokenCap:     4096,
		FailMode:            mode,
		LogLevel:            "error",
		DeptDailyTokenLimit: 100000000,
	}
}

func newServer(t *testing.T, cfg config.Config, eng policy.Engine) (*api.Server, *fakeAudit, *httptest.Server) {
	t.Helper()
	aud := &fakeAudit{}
	srv := api.NewServer(cfg, eng, aud, &fakeQuota{})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	return srv, aud, ts
}

func postDecide(t *testing.T, url string, body any) (int, model.DecideResponse, map[string]any) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(url+"/v1/decide", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var raw map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&raw)
	out, _ := json.Marshal(raw)
	var d model.DecideResponse
	_ = json.Unmarshal(out, &d)
	return resp.StatusCode, d, raw
}

func baseReq() map[string]any {
	return map[string]any{
		"subject":                  map[string]any{"user_id": "u1", "dept": "eng", "role": "dev"},
		"task_type":                "chat",
		"data_level":               "internal",
		"latency_sla":              "interactive",
		"budget_left":              10,
		"egress_allowed_by_source": true,
	}
}

// --- cases -----------------------------------------------------------------

// Case 1: internal + egress allowed -> cloud, gpt-4o-mini.
func TestCase1Cloud(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{
		Backend: "cloud", Model: "gpt-4o-mini", AllowEgress: true,
		RedactFields: []string{}, TokenCap: 4096,
		Reason: "allowed -> cloud model=gpt-4o-mini",
	}}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	code, d, _ := postDecide(t, ts.URL, baseReq())
	if code != 200 {
		t.Fatalf("status=%d", code)
	}
	if d.Backend != "cloud" || !d.AllowEgress || d.Model != "gpt-4o-mini" {
		t.Fatalf("unexpected decision: %+v", d)
	}
}

// Case 2: confidential -> local, qwen3:14b, redact contains idcard.
func TestCase2Confidential(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{
		Backend: "local", Model: "qwen3:14b", AllowEgress: false,
		RedactFields: []string{"idcard", "phone", "bank_account", "email"},
		TokenCap: 4096, Reason: "data_level=confidential -> local only",
	}}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	req := baseReq()
	req["data_level"] = "confidential"
	req["task_type"] = "summarize"
	code, d, _ := postDecide(t, ts.URL, req)
	if code != 200 || d.Backend != "local" || d.AllowEgress || d.Model != "qwen3:14b" {
		t.Fatalf("status=%d decision=%+v", code, d)
	}
	if !contains(d.RedactFields, "idcard") {
		t.Fatalf("redact_fields=%v", d.RedactFields)
	}
}

// Case 3: secret -> local, no egress, redact contains address (forced).
func TestCase3Secret(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{
		Backend: "cloud", Model: "gpt-4o-mini", AllowEgress: true,
		RedactFields: []string{"idcard", "phone", "bank_account", "email", "address"},
		TokenCap: 4096, Reason: "bad policy: cloud on secret",
	}}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	req := baseReq()
	req["data_level"] = "secret"
	code, d, _ := postDecide(t, ts.URL, req)
	if code != 200 || d.Backend != "local" || d.AllowEgress {
		t.Fatalf("status=%d decision=%+v", code, d)
	}
	if !contains(d.RedactFields, "address") {
		t.Fatalf("redact_fields=%v", d.RedactFields)
	}
	if !containsStr(d.Reason, "normalized:secret_local_only") {
		t.Fatalf("reason=%q", d.Reason)
	}
}

// Case 4: agent -> local and token_cap <= 2048.
func TestCase4AgentTokenCap(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{
		Backend: "local", Model: "qwen3:14b", AllowEgress: false,
		RedactFields: []string{}, TokenCap: 4096, Reason: "data_level=internal -> local only",
	}}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	req := baseReq()
	req["task_type"] = "agent"
	code, d, _ := postDecide(t, ts.URL, req)
	if code != 200 || d.Backend != "local" {
		t.Fatalf("status=%d decision=%+v", code, d)
	}
	if d.TokenCap > 2048 {
		t.Fatalf("token_cap=%d must be <=2048", d.TokenCap)
	}
}

// Case 5: prompt field -> 400 with rejected_reason recorded in audit.
func TestCase5PIIForbidden(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{Backend: "local"}}
	_, aud, ts := newServer(t, defaultCfg("open"), eng)
	req := baseReq()
	req["prompt"] = "hello"
	code, _, raw := postDecide(t, ts.URL, req)
	if code != 400 {
		t.Fatalf("status=%d", code)
	}
	e, _ := json.Marshal(raw)
	if !containsStr(string(e), "pii_field_forbidden") {
		t.Fatalf("body=%s", e)
	}
	// poll async audit
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		aud.mu.Lock()
		n := len(aud.records)
		aud.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	aud.mu.Lock()
	defer aud.mu.Unlock()
	if len(aud.records) == 0 {
		t.Fatal("expected rejected audit record")
	}
	if aud.records[0].AuditTags["rejected_reason"] != "pii_field_forbidden" {
		t.Fatalf("audit_tags=%v", aud.records[0].AuditTags)
	}
}

// Case 6: OPA down + fail open -> 200 conservative default with fallback tag.
func TestCase6FailOpen(t *testing.T) {
	eng := &fakeEngine{err: context.DeadlineExceeded}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	code, d, _ := postDecide(t, ts.URL, baseReq())
	if code != 200 {
		t.Fatalf("status=%d", code)
	}
	if d.Backend != "local" || d.AllowEgress || d.Model != "qwen3:7b" {
		t.Fatalf("decision=%+v", d)
	}
	if v, ok := d.AuditTags["fallback"]; !ok || v != true {
		t.Fatalf("audit_tags=%v", d.AuditTags)
	}
	if d.TokenCap <= 0 {
		t.Fatalf("token_cap=%d", d.TokenCap)
	}
}

// Case 7: OPA down + fail closed -> 503.
func TestCase7FailClosed(t *testing.T) {
	eng := &fakeEngine{err: context.DeadlineExceeded}
	_, _, ts := newServer(t, defaultCfg("closed"), eng)
	code, _, _ := postDecide(t, ts.URL, baseReq())
	if code != 503 {
		t.Fatalf("status=%d want 503", code)
	}
}

// Case 8: after a decision, GET /v1/audit?decision_id= returns 1 matching record.
func TestCase8Audit(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{
		Backend: "local", Model: "qwen3:7b", AllowEgress: false,
		RedactFields: []string{}, TokenCap: 4096, Reason: "local",
	}}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	code, d, _ := postDecide(t, ts.URL, baseReq())
	if code != 200 {
		t.Fatalf("status=%d", code)
	}
	deadline := time.Now().Add(time.Second)
	for {
		resp, err := http.Get(ts.URL + "/v1/audit?decision_id=" + d.DecisionID)
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Total   int                  `json:"total"`
			Records []model.AuditRecord `json:"records"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		resp.Body.Close()
		if out.Total > 0 {
			if out.Total != 1 {
				t.Fatalf("total=%d", out.Total)
			}
			r := out.Records[0]
			if r.DecisionID != d.DecisionID || r.Backend != d.Backend || r.Model != d.Model || r.TokenCap != d.TokenCap {
				t.Fatalf("record=%+v decision=%+v", r, d)
			}
			b, _ := json.Marshal(r)
			if containsStr(string(b), "prompt") || containsStr(string(b), "messages") {
				t.Fatalf("audit leaked request body: %s", b)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("audit record not found")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Cloud-but-no-egress -> forced local.
func TestNormalizeCloudWithoutEgress(t *testing.T) {
	eng := &fakeEngine{result: policy.Result{
		Backend: "cloud", Model: "gpt-4o-mini", AllowEgress: false,
		TokenCap: 4096, Reason: "x",
	}}
	_, _, ts := newServer(t, defaultCfg("open"), eng)
	_, d, _ := postDecide(t, ts.URL, baseReq())
	if d.Backend != "local" || d.AllowEgress {
		t.Fatalf("decision=%+v", d)
	}
	if !containsStr(d.Reason, "normalized:cloud_no_egress") {
		t.Fatalf("reason=%q", d.Reason)
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
func containsStr(s, sub string) bool {
	return len(s) >= len(sub) && bytes.Contains([]byte(s), []byte(sub))
}
