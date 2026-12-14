# Contributing to Beaver

> 简体中文: [CONTRIBUTING.zh-CN.md](CONTRIBUTING.zh-CN.md) · English: CONTRIBUTING.md

Thanks for helping make Beaver better! This project is young, and every kind of help counts: reporting bugs, clarifying docs, adding tests, fixing issues, or proposing ideas.

Please take two minutes to read this guide first. It will get your changes merged faster and save round trips.

## Contents

- [Code of conduct](#code-of-conduct)
- [How you can help](#how-you-can-help)
- [Reporting issues](#reporting-issues)
- [Development setup](#development-setup)
- [Workflow](#workflow)
- [Commit conventions](#commit-conventions)
- [Testing requirements](#testing-requirements)
- [Design constraints (important)](#design-constraints-important)
- [Review and merge](#review-and-merge)

## Code of conduct

We are committed to making participation harassment-free for everyone, regardless of age, body size, disability, ethnicity, gender identity, experience level, nationality, appearance, race, religion, or sexual orientation.

- **Be kind**: respect differing views and experience; give constructive feedback.
- **Zero tolerance**: harassment, personal attacks, and discriminatory language are not acceptable.
- **Critique code, not people**: stay curious and assume good intent.

If you encounter inappropriate behavior, @ a maintainer in an issue — we will handle it.

## How you can help

| Type | Examples |
|------|----------|
| 🐛 Bug | a decision result that looks wrong, a missed normalization rule, an audit query error |
| 📖 Docs | unclear README wording, missing config entries, outdated integration examples |
| ✅ Tests | edge cases, more Rego tests, mocked connector scenarios |
| 💡 Feature | roadmap items v0.2–v0.5, new connectors, new policy samples |
| 🔧 Engineering | slimmer Dockerfile, CI, performance work, observability |

Not sure whether an idea fits? Open an issue to discuss it first and avoid wasted work.

## Reporting issues

When opening an issue, include as much as you can:

1. **Reproduction steps**: a minimal request body (**never paste real prompts or sensitive data**).
2. **Expected vs. actual behavior**.
3. **Environment**: version/commit, deployment method (compose / binary), relevant env vars.
4. **Logs**: `decision_id`, `trace_id`, error output — again, redacted.

For security issues, please **do not** disclose them in a public issue. Contact a maintainer directly.

## Development setup

You'll need:

- Go **1.22+**
- OPA CLI (for `make opa-test`, [install guide](https://www.openpolicyagent.org/docs/latest/#running-opa))
- Docker + Docker Compose (end-to-end verification)
- Python 3.11+ (only if changing the LiteLLM connector)

Get it running locally:

```bash
git clone git@github.com:<your-username>/beaver.git
cd beaver
make compose-up          # starts beaver + postgres + redis + opa
curl -s localhost:8080/healthz
```

Dependencies are vendored (`vendor/`), so both source builds and image builds work offline, without reaching a Go proxy.

## Workflow

1. **Fork** the repo to your GitHub account and clone it.
2. **Create a branch**: `git checkout -b feat/xxx` or `fix/xxx`. Keep one PR to one thing.
3. **Make changes**: keep the diff focused; format Go code with `gofmt`.
4. **Test locally**: `make test && make opa-test`; for end-to-end behavior, also `make compose-up` and verify with curl.
5. **Commit** using the conventions below.
6. **Push and open a PR** against `master`. In the description, state *what changed / why / how you verified it*.

## Commit conventions

We recommend [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>: <short description>

[optional body: why this change]
[optional footer: e.g. Closes #12]
```

Common types:

- `feat` — new feature
- `fix` — bug fix
- `docs` — documentation
- `test` — tests
- `refactor` — behavior-preserving refactor
- `chore` — build/deps/misc

Example: `fix: clamp agent token_cap to 2048`

## Testing requirements

| Change area | Required checks |
|-------------|-----------------|
| `internal/api`, `internal/model` | `make test` |
| `policies/decide.rego` | `make opa-test`, plus update `test/policy_test.rego` |
| `internal/store` | `make test` + compose end-to-end |
| `connectors/` | mock verification: normal rewrite + pass-through when Beaver is down |
| anything else | at least `make test` |

Add a test for every new behavior; when fixing a bug, add a case that reproduces it.

## Design constraints (important)

Beaver is an **out-of-path decision plane**. These red lines must not be crossed:

- ❌ No protocol proxying, no SSE forwarding, no touching request byte streams.
- ❌ No homegrown tokenizer billing — pass through provider usage only.
- ❌ No accepting prompt / messages / text or any free-text field that may contain PII.
- ❌ No telemetry or phone-home; no external network calls besides OPA.
- ✅ Keep the decision path short and predictable; audit writes are async and never block the response.
- ✅ If the decision plane fails, it must not block main traffic (default `BEAVER_FAIL_MODE=open`).

If a feature conflicts with any of the above, open an issue to discuss it before submitting a PR.

## Review and merge

- PRs must pass `make test` and `make opa-test`; CI runs both again.
- Maintainers reply within 1–3 days; larger changes may take a few rounds of discussion.
- Merge style: rebase and fast-forward, keeping history linear.
- After merge, please delete your source branch to keep the repo tidy.

Thanks again for your time. Every contribution, big or small, is taken seriously. 🦫
