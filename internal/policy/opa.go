package policy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// OPA implements Engine by calling OPA's data API over HTTP.
type OPA struct {
	url        string
	policyPath string
	client     *http.Client
}

// NewOPA builds an OPA-backed engine.
func NewOPA(url, policyPath string, timeout time.Duration) *OPA {
	return &OPA{
		url:        strings.TrimRight(url, "/"),
		policyPath: strings.TrimPrefix(policyPath, "/"),
		client:     &http.Client{Timeout: timeout},
	}
}

// Evaluate POSTs {"input": ...} to {url}/v1/{policyPath} and returns result.
func (o *OPA) Evaluate(ctx context.Context, input map[string]any) (Result, error) {
	endpoint := o.url + "/v1/" + o.policyPath
	payload, err := json.Marshal(map[string]any{"input": input})
	if err != nil {
		return Result{}, fmt.Errorf("marshal opa input: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return Result{}, fmt.Errorf("build opa request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("opa request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Result{}, fmt.Errorf("read opa response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{}, fmt.Errorf("opa status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var envelope struct {
		Result *Result `json:"result"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return Result{}, fmt.Errorf("decode opa response: %w", err)
	}
	if envelope.Result == nil {
		return Result{}, fmt.Errorf("opa result undefined: %s", strings.TrimSpace(string(body)))
	}
	return *envelope.Result, nil
}
