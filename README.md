# Beaver

> 简体中文: [README.zh-CN.md](README.zh-CN.md) · English: README.md

<p align="center"><em>A lightweight, out-of-path AI policy decision plane — it doesn't proxy traffic, it only decides.</em></p>

<p align="center">
  <a href="https://github.com/kellanfan/beaver"><img src="https://img.shields.io/badge/Beaver-v0.1.0-2f7d6f?style=flat-square" alt="version"></a>
  <a href="https://www.apache.org/licenses/LICENSE-2.0"><img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="license"></a>
  <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&logo=go" alt="Go 1.22+">
  <img src="https://img.shields.io/badge/OPA-1.23-5c4ee5?style=flat-square" alt="OPA 1.23">
  <img src="https://img.shields.io/badge/Rego-v1-orange?style=flat-square" alt="Rego v1">
  <a href="CONTRIBUTING.md"><img src="https://img.shields.io/badge/PRs-welcome-brightgreen?style=flat-square" alt="PRs welcome"></a>
</p>

**Source**: [https://github.com/kellanfan/beaver](https://github.com/kellanfan/beaver) · **Contributing**: [CONTRIBUTING.md](CONTRIBUTING.md) · **API contract**: [openapi.yaml](openapi.yaml)

---

Beaver does not proxy traffic, forward SSE, or touch request byte streams. It doesn't implement its own tokenizer billing either. It answers just four questions: **should this request run locally or in the cloud, can it egress, which fields must be redacted, and what is the token cap?** If the decision plane goes down, it fails open with a conservative verdict and never blocks the main traffic.

The name comes from beavers building dams to divert water — they don't swallow or forward the water, they only decide where it goes.

## Why Beaver

- **Out-of-path, non-invasive**: hangs beside the call chain as a decision API. No proxy changes, no byte streams touched. If it dies, traffic keeps flowing (`BEAVER_FAIL_MODE=open`).
- **Compliance built in**: `secret` data is forced local, requests carrying PII fields are rejected, and policy output is normalized as a backstop — so a buggy policy can't create a compliance hole.
- **Policy as code**: Rego rules live outside the binary and can be hot-reloaded. Business semantics (who may egress, which tasks must stay local) are decoupled from code.
- **No reinventing the wheel**: no tokenizer — provider usage is passed through; quota counting goes to Redis, auditing to PostgreSQL.
- **Auditable**: every decision is logged; summaries are queryable and contain no request body or prompt.
- **Small, fast, stable**: a single Go binary, ~10MB final image, decision path P99 < 50ms (excluding OPA network time).

## Architecture

```
                ┌──────────────┐
   decision ───▶ │   LiteLLM    │  (log_pre_api_call hook)
   request       │  Connector   │   no prompt
                └──────┬───────┘
                       │ POST /v1/decide
                       ▼
                ┌──────────────┐
                │   beaverd    │  Go service, out-of-path decisions
                └──┬───┬───┬───┘
         ┌─────────┘   │   └─────────┐
         ▼             ▼             ▼
   ┌──────────┐  ┌──────────┐  ┌──────────┐
   │   OPA    │  │ Postgres │  │  Redis   │
   │  (Rego)  │  │ (audit)  │  │ (quota)  │
   └──────────┘  └──────────┘  └──────────┘
```

- **OPA**: Rego policy is external and hot-reloadable; falls back to a conservative default when unavailable (open mode).
- **Postgres**: audit records are written asynchronously; `GET /v1/audit` returns summaries (never request bodies).
- **Redis**: per-department daily token quota; when exceeded, `budget_left=0` is injected into the policy input.

## Quick start (up in 10 minutes)

Prerequisites: Docker + Docker Compose (for local tests, also Go 1.22+ and the OPA CLI).

```bash
git clone https://github.com/kellanfan/beaver.git
cd beaver
make compose-up          # docker compose up -d --build: beaver + postgres + redis + opa
curl -s localhost:8080/healthz
# {"status":"ok"}
```

Send a decision request:

```bash
curl -s -X POST localhost:8080/v1/decide \
  -H 'Content-Type: application/json' \
  -d '{
    "subject": {"user_id":"u1","dept":"eng","role":"dev"},
    "task_type":"chat",
    "data_level":"internal",
    "latency_sla":"interactive",
    "budget_left":10,
    "egress_allowed_by_source":true
  }'
```

Expected (cloud): `backend=cloud, allow_egress=true, model=gpt-4o-mini`.

Query the audit log:

```bash
curl -s "localhost:8080/v1/audit?dept=eng&limit=10"
```

Stop the stack: `make compose-down`.

## LiteLLM integration

Register the connector in `litellm_config.yaml`:

```yaml
model_list:
  - model_name: auto
    litellm_params:
      model: gpt-4o-mini
      api_key: os.environ/OPENAI_API_KEY
callbacks:
  - connectors.litellm_callback.policy_logger
```

In `log_pre_api_call`, the connector calls Beaver and applies the verdict by overriding `kwargs["model"]`, `api_base` (pointing to a local vLLM when `backend=local`), and `max_tokens` (bounded by `token_cap`). It stores the decision in `metadata["_beaver"]`. If Beaver is unreachable, it only logs and lets the request through unchanged. Logs contain only `decision_id` and `reason` — never any prompt.

Environment variables: `BEAVER_URL` (default `http://beaver:8080/v1/decide`) and `BEAVER_LOCAL_API_BASE` (default `http://vllm-local:8000/v1`).

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `BEAVER_LISTEN_ADDR` | `:8080` | HTTP listen address |
| `BEAVER_OPA_URL` | `http://opa:8181` | OPA address |
| `BEAVER_OPA_POLICY_PATH` | `data/beaver/decide` | Evaluation path |
| `BEAVER_OPA_TIMEOUT_MS` | `800` | Timeout; falls back to conservative default |
| `BEAVER_PG_DSN` | required | PostgreSQL connection string |
| `BEAVER_REDIS_ADDR` | `redis:6379` | Quota counter |
| `BEAVER_DEFAULT_TOKEN_CAP` | `4096` | Default token cap |
| `BEAVER_FAIL_MODE` | `open` | `open` = fail open; `closed` = 503 |
| `BEAVER_LOG_LEVEL` | `info` | Log level |
| `BEAVER_DEPT_DAILY_TOKEN_LIMIT` | `100000000` | Daily per-department token limit (injects `budget_left=0` when exceeded) |

## API

- `POST /v1/decide` — takes request features, returns a decision. Top-level `prompt` / `messages` / `text` fields are rejected (400).
- `GET /v1/audit` — query decision summaries. Params: `user_id`, `dept`, `decision_id`, `from`, `to`, `limit`.
- `GET /healthz` — liveness probe.
- `GET /readyz` — readiness probe (checks Postgres/Redis).

See [openapi.yaml](openapi.yaml) for the full API contract.

## Project layout

```
beaver/
├── cmd/beaver/main.go        # entrypoint, graceful shutdown
├── internal/
│   ├── api/                  # routes, validation, normalization, audit query
│   ├── policy/               # PolicyEngine interface + OPA implementation
│   ├── store/                # PostgreSQL audit, Redis quota
│   ├── model/                # DecideRequest/DecideResponse contract
│   └── config/               # BEAVER_* env parsing
├── policies/decide.rego      # policy rules (external, hot-reloadable)
├── connectors/               # LiteLLM connector and sample config
├── test/                     # Go cases + Rego policy tests
├── Dockerfile                # multi-stage build, ~10MB image
├── docker-compose.yml        # beaver + postgres + redis + opa
├── Makefile                  # build / test / run / compose-* / opa-test
└── openapi.yaml
```

## Testing

```bash
make test       # Go unit tests: 8 acceptance cases + normalization edges
make opa-test   # Rego policy unit tests (requires OPA CLI)
make build      # compile binary to bin/beaverd
```

> **OPA version note**: the legacy slash query `opa eval 'data/beaver/decide'` is parsed as division in OPA 1.x and will fail. Use dot syntax `opa eval -d policies/decide.rego -i test/testdata.json 'data.beaver.decide'`, or simply `make opa-test` (`opa test`, recommended). The Dockerfile/compose use OPA 1.23.2.

## Roadmap

v0.1 covers out-of-path decisions only. The following are **planned, not implemented** — contributions welcome (see [CONTRIBUTING.md](CONTRIBUTING.md)):

| Version | Direction | Reserved hook |
|---------|-----------|---------------|
| v0.2 | `internal/policy` extauthz implementation for Higress / Envoy interception | `PolicyEngine` interface |
| v0.3 | `internal/redact` reversible redaction (short-TTL Redis map + placeholder restore) | `reversible_redact` field |
| v0.4 | `internal/eval` shadow sampling to tune router thresholds | — |
| v0.5 | `internal/ledger` per-department / per-tag ledger and chargeback | `audit_tags` field |

## Contributing

All contributions are welcome: bug reports, ideas, docs, code. Please read [CONTRIBUTING.md](CONTRIBUTING.md) first — it covers dev setup, branch and commit conventions, testing requirements, and the code of conduct.

Quick start:

```bash
# 1. Fork the repo and clone your copy
git clone git@github.com:<your-username>/beaver.git
cd beaver

# 2. Create a branch
git checkout -b feat/your-feature

# 3. Run the full test suite
make test && make opa-test

# 4. Commit and push, then open a Pull Request on GitHub
git commit -m "feat: short description"
git push origin feat/your-feature
```

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat:` / `fix:` / `docs:` / `test:` / `refactor:`). When adding or changing policy rules, **update `test/policy_test.rego` accordingly**; no change may introduce traffic proxying, SSE forwarding, or a tokenizer implementation.

## Contributors

| Role | Contributor |
|------|-------------|
| Maintainer | [@kellanfan](https://github.com/kellanfan) |

Thanks to everyone who files issues, sends PRs, or improves the docs. See the full list on the [GitHub contributors page](https://github.com/kellanfan/beaver/graphs/contributors). When you submit a PR, feel free to add yourself to the table above.

## Acknowledgements

The architecture and API design draw on the policy-as-code ideas behind OPA/Rego and the callback extension mechanism of LiteLLM. Thanks to all the open-source projects that make this lightweight "sidecar decision" shape possible.

## License

[Apache-2.0](LICENSE).
