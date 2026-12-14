# Beaver

> English: [README.md](README.md) · 简体中文: README.zh-CN.md

<p align="center"><em>轻量、旁路运行的 AI 策略决策面 —— 不代理流量，只出裁决。</em></p>

<p align="center">
  <a href="https://gitee.com/icyfankai/beaver"><img src="https://img.shields.io/badge/Beaver-v0.1.0-2f7d6f?style=flat-square" alt="version"></a>
  <a href="https://www.apache.org/licenses/LICENSE-2.0"><img src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square" alt="license"></a>
  <img src="https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&logo=go" alt="Go 1.22+">
  <img src="https://img.shields.io/badge/OPA-1.23-5c4ee5?style=flat-square" alt="OPA 1.23">
  <img src="https://img.shields.io/badge/Rego-v1-orange?style=flat-square" alt="Rego v1">
  <a href="CONTRIBUTING.md"><img src="https://img.shields.io/badge/PRs-welcome-brightgreen?style=flat-square" alt="PRs welcome"></a>
</p>

**源码**：[GitHub（主仓库）](https://github.com/kellanfan/beaver) · [Gitee（镜像）](https://gitee.com/icyfankai/beaver) · **贡献指南**：[CONTRIBUTING.zh-CN.md](CONTRIBUTING.zh-CN.md) · **API 契约**：[openapi.yaml](openapi.yaml)

---

Beaver 不代理流量、不转发 SSE、不碰请求字节流，也不自己实现 tokenizer 计费。它只回答四个问题：**这个请求走本地还是云端、能不能出网、脱敏哪些字段、Token 上限多少**。决策面挂掉时默认放行保守裁决，不阻断主流量。

名字来自河狸筑坝分流——不吞水、不转发水，只决定水的去向。

## 为什么用 Beaver

- **旁路，不侵入**：以决策 API 的形式挂在调用链旁边，不改代理、不碰字节流。挂掉也不影响主流量（`BEAVER_FAIL_MODE=open`）。
- **合规内建**：`secret` 数据强制本地、含 PII 字段的请求直接拒绝、策略输出经过归一化兜底，防止策略写错造成合规漏洞。
- **策略即代码**：Rego 规则外置，可热加载；业务语义（谁能出网、什么任务必须本地）与代码解耦。
- **不重复造轮子**：不实现 tokenizer，只透传各厂 usage；配额计数交给 Redis，审计交给 PostgreSQL。
- **可审计**：每次决策落库，摘要可查；审计记录不含任何请求体或 prompt。
- **小、快、稳**：单 Go 二进制，最终镜像约 10MB；决策路径 P99 < 50ms（不含 OPA 网络）。

## 架构

```
                ┌──────────────┐
   决策请求 ───▶ │   LiteLLM    │  (连接器 log_pre_api_call)
   (无 prompt)   │  Connector   │
                └──────┬───────┘
                       │ POST /v1/decide
                       ▼
                ┌──────────────┐
                │   beaverd    │  Go 服务，旁路决策
                └──┬───┬───┬───┘
         ┌─────────┘   │   └─────────┐
         ▼             ▼             ▼
   ┌──────────┐  ┌──────────┐  ┌──────────┐
   │   OPA    │  │ Postgres │  │  Redis   │
   │ (Rego)   │  │ (审计日志)│  │ (配额计数)│
   └──────────┘  └──────────┘  └──────────┘
```

- **OPA**：Rego 策略外置，可热加载；不可用时走保守默认（open 模式）。
- **Postgres**：决策日志异步落库，`GET /v1/audit` 查询摘要（不含请求体）。
- **Redis**：部门日配额计数；超额时向策略注入 `budget_left=0`。

## 快速启动（10 分钟跑起来）

前置：Docker + Docker Compose（本地跑测试另需 Go 1.22+、OPA CLI）。

```bash
# GitHub（主仓库，推荐）
git clone https://github.com/kellanfan/beaver.git
# 若 GitHub 访问受限，可用 Gitee 镜像
git clone https://gitee.com/icyfankai/beaver.git
cd beaver
make compose-up          # docker compose up -d --build，起 beaver+postgres+redis+opa
curl -s localhost:8080/healthz
# {"status":"ok"}
```

发一个决策请求：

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

预期（cloud）：`backend=cloud, allow_egress=true, model=gpt-4o-mini`。

查审计：

```bash
curl -s "localhost:8080/v1/audit?dept=eng&limit=10"
```

停服：`make compose-down`。

## 接入 LiteLLM

在 `litellm_config.yaml` 注册连接器：

```yaml
model_list:
  - model_name: auto
    litellm_params:
      model: gpt-4o-mini
      api_key: os.environ/OPENAI_API_KEY
callbacks:
  - connectors.litellm_callback.policy_logger
```

连接器在 `log_pre_api_call` 里调用 Beaver，据此覆盖 `kwargs["model"]`、`api_base`（local 时指向本地 vLLM）、`max_tokens`（受 token_cap 约束），并把裁决写入 `metadata["_beaver"]`。Beaver 宕机时只记日志、请求原样放行。日志只记 `decision_id` 与 `reason`，不记任何 prompt。

环境变量：`BEAVER_URL`（默认 `http://beaver:8080/v1/decide`）、`BEAVER_LOCAL_API_BASE`（默认 `http://vllm-local:8000/v1`）。

## 配置

| 变量 | 默认 | 说明 |
|------|------|------|
| `BEAVER_LISTEN_ADDR` | `:8080` | HTTP 监听 |
| `BEAVER_OPA_URL` | `http://opa:8181` | OPA 地址 |
| `BEAVER_OPA_POLICY_PATH` | `data/beaver/decide` | 求值路径 |
| `BEAVER_OPA_TIMEOUT_MS` | `800` | 超时走保守默认 |
| `BEAVER_PG_DSN` | 必填 | PostgreSQL 连接串 |
| `BEAVER_REDIS_ADDR` | `redis:6379` | 配额计数 |
| `BEAVER_DEFAULT_TOKEN_CAP` | `4096` | 默认 Token 上限 |
| `BEAVER_FAIL_MODE` | `open` | `open`=旁路放行；`closed`=503 |
| `BEAVER_LOG_LEVEL` | `info` | 日志级别 |
| `BEAVER_DEPT_DAILY_TOKEN_LIMIT` | `100000000` | 部门日 Token 限额（超额注入 budget_left=0） |

## API

- `POST /v1/decide` — 输入请求特征，输出裁决。禁止 `prompt`/`messages`/`text` 顶层字段（400）。
- `GET /v1/audit` — 查询决策日志摘要。参数：`user_id`、`dept`、`decision_id`、`from`、`to`、`limit`。
- `GET /healthz` — 存活探针。
- `GET /readyz` — 就绪探针（检查 Postgres/Redis）。

完整 API 契约见 [openapi.yaml](openapi.yaml)。

## 项目结构

```
beaver/
├── cmd/beaver/main.go        # 进程入口、优雅退出
├── internal/
│   ├── api/                  # 路由、校验、裁决归一化、审计查询
│   ├── policy/               # PolicyEngine 接口 + OPA 实现
│   ├── store/                # PostgreSQL 审计、Redis 配额
│   ├── model/                # DecideRequest/DecideResponse 契约
│   └── config/               # BEAVER_* 环境变量解析
├── policies/decide.rego      # 策略规则（外置，可热加载）
├── connectors/               # LiteLLM 连接器与示例配置
├── test/                     # Go 用例 + Rego 策略测试
├── Dockerfile                # 多阶段构建，~10MB 镜像
├── docker-compose.yml        # beaver + postgres + redis + opa
├── Makefile                  # build / test / run / compose-* / opa-test
└── openapi.yaml
```

## 测试

```bash
make test       # Go 单元测试：8 个验收用例 + 归一化边界
make opa-test   # OPA 策略单元测试（需 opa CLI）
make build      # 编译二进制到 bin/beaverd
```

> **OPA 版本说明**：旧式斜杠查询 `opa eval 'data/beaver/decide'` 在 OPA 1.x 中会被解析为除法而报错。请用点语法 `opa eval -d policies/decide.rego -i test/testdata.json 'data.beaver.decide'`，或直接用 `make opa-test`（`opa test`，推荐）。本项目 Dockerfile/compose 使用 OPA 1.23.2。

## 路线图

v0.1 只做旁路决策。以下按阶段规划，**尚未实现**，欢迎认领（见 [CONTRIBUTING.zh-CN.md](CONTRIBUTING.zh-CN.md)）：

| 版本 | 方向 | 预留位 |
|------|------|--------|
| v0.2 | `internal/policy` 增加 extauthz 实现，接 Higress / Envoy 拦截模式 | `PolicyEngine` 接口 |
| v0.3 | `internal/redact` 可逆脱敏（Redis 短 TTL 映射 + 占位符还原） | `reversible_redact` 字段 |
| v0.4 | `internal/eval` 双跑采样，喂给路由器调阈值 | — |
| v0.5 | `internal/ledger` 部门/标签账本与 Chargeback | `audit_tags` 字段 |

## 贡献

欢迎任何形式的贡献：报告 bug、提出想法、改进文档、写代码。请先读 [CONTRIBUTING.zh-CN.md](CONTRIBUTING.zh-CN.md)，里面包含开发环境搭建、分支与提交规范、测试要求和行为准则。

快速入门：

```bash
# 1. Fork 仓库并克隆你的副本
git clone git@gitee.com:<你的用户名>/beaver.git
cd beaver

# 2. 建分支
git checkout -b feat/your-feature

# 3. 改动后跑全套测试
make test && make opa-test

# 4. 提交并推送，然后在 Gitee 上提 Pull Request
git commit -m "feat: 简短描述"
git push origin feat/your-feature
```

提交信息推荐使用 [Conventional Commits](https://www.conventionalcommits.org/)（`feat:` / `fix:` / `docs:` / `test:` / `refactor:`）。新增或修改策略规则时，请**同步更新** `test/policy_test.rego`；任何改动都不得引入代理转发、SSE 透传或 tokenizer 实现。

## 贡献人员

| 角色 | 贡献者 |
|------|--------|
| 维护者 | [@icyfankai](https://gitee.com/icyfankai) |

感谢每一位提交 issue、PR 或改进文档的人。完整列表见 [Gitee 贡献者页面](https://gitee.com/icyfankai/beaver/graphs/contributors)。提交 PR 时欢迎把自己加进上表。

## 致谢

架构与 API 设计参考了 OPA / Rego 的策略即代码理念，以及 LiteLLM 的回调扩展机制。感谢所有让"旁路决策"这种轻量形态成为可能的开源项目。

## 许可证

[Apache-2.0](LICENSE)。
