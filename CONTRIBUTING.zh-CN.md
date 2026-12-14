# 参与贡献 Beaver

> English: [CONTRIBUTING.md](CONTRIBUTING.md) · 简体中文: CONTRIBUTING.zh-CN.md

感谢你愿意让 Beaver 变得更好！这个项目还年轻，任何形式的帮助都有价值：报告 bug、澄清文档、补测试、修问题、提新想法。

参与前请先花两分钟读完这份指南。它会让你的改动更快被合并，也省去来回沟通。

## 目录

- [行为准则](#行为准则)
- [我能做什么](#我能做什么)
- [报告问题](#报告问题)
- [开发环境](#开发环境)
- [开发流程](#开发流程)
- [提交规范](#提交规范)
- [测试要求](#测试要求)
- [设计约束（重要）](#设计约束重要)
- [Review 与合并](#review-与合并)

## 行为准则

我们承诺：无论年龄、体型、残障、族裔、性别认同、经验水平、国籍、外貌、种族、宗教或性取向，所有人都可无障碍参与。

- **友善**：尊重不同观点与经验，给出建设性反馈。
- **零容忍**：骚扰、人身攻击、歧视性言论一律不被接受。
- **就事论事**：批评代码而非人；保持好奇，默认他人善意。

遇到不当行为可在 issue 中 @ 维护者，我们会处理。

## 我能做什么

| 类型 | 例子 |
|------|------|
| 🐛 Bug | 某个裁决结果不符合预期、归一化漏规则、审计查询报错 |
| 📖 文档 | README 表述不清、配置表缺项、接入示例过时 |
| ✅ 测试 | 补边界用例、增加 Rego 测试、mock 连接器场景 |
| 💡 特性 | 路线图里的 v0.2~v0.5、新的连接器、新的策略样例 |
| 🔧 工程 | Dockerfile 瘦身、CI、性能优化、日志可观测性 |

不确定你的想法是否合适？先开一个 issue 讨论，避免白做。

## 报告问题

开 issue 时请尽量提供：

1. **复现步骤**：最小的请求体（**不要贴真实 prompt 或任何敏感数据**）。
2. **期望行为 vs 实际行为**。
3. **环境**：版本/commit、部署方式（compose / 二进制）、相关环境变量。
4. **日志**：`decision_id`、`trace_id`、错误输出（同样请脱敏）。

安全相关问题请**不要**在公开 issue 里披露，直接联系维护者。

## 开发环境

需要：

- Go **1.22+**
- OPA CLI（用于 `make opa-test`，[安装说明](https://www.openpolicyagent.org/docs/latest/#running-opa)）
- Docker + Docker Compose（端到端验证）
- Python 3.11+（仅改 LiteLLM 连接器时需要）

本地跑起来：

```bash
git clone git@gitee.com:<你的用户名>/beaver.git
cd beaver
make compose-up          # 起 beaver + postgres + redis + opa
curl -s localhost:8080/healthz
```

依赖已 vendor（`vendor/`），源码构建与镜像构建都可离线完成，无需访问 Go proxy。

## 开发流程

1. **Fork** 仓库到你的 Gitee 账号，clone 到本地。
2. **建分支**：`git checkout -b feat/xxx` 或 `fix/xxx`。一个 PR 只做一件事。
3. **改动**：保持改动聚焦；代码用 `gofmt` 格式化。
4. **自测**：`make test && make opa-test`，涉及端到端行为时再 `make compose-up` 手动 curl 验证。
5. **提交**：按下面的规范写 commit message。
6. **推送并提 PR**：目标分支 `master`，在描述里写清楚"改了什么 / 为什么 / 怎么验证"。

## 提交规范

推荐 [Conventional Commits](https://www.conventionalcommits.org/)：

```
<type>: <简短描述>

[可选正文：为什么这么改]
[可选脚注：关联 issue，如 Closes #12]
```

常用 `type`：

- `feat` — 新功能
- `fix` — 修 bug
- `docs` — 文档
- `test` — 测试
- `refactor` — 重构（不改变行为）
- `chore` — 构建/依赖/杂项

示例：`fix: agent 任务 token_cap 未按 2048 收敛`

## 测试要求

| 改动范围 | 必须做的验证 |
|----------|--------------|
| `internal/api`、`internal/model` | `make test` |
| `policies/decide.rego` | `make opa-test`，并同步更新 `test/policy_test.rego` |
| `internal/store` | `make test` + compose 端到端 |
| `connectors/` | mock 验证：正常改写 + Beaver 宕机时放行 |
| 无关代码 | 至少 `make test` |

新增行为请配对应测试；修 bug 请加一个能复现该 bug 的用例。

## 设计约束（重要）

Beaver 的定位是**旁路决策面**，以下红线不可越界：

- ❌ 不做协议代理、不转发 SSE、不碰请求字节流。
- ❌ 不自己实现 tokenizer 计费，只透传各厂 usage。
- ❌ 不接收 prompt / messages / text 等可能含 PII 的自由文本字段。
- ❌ 不接遥测、不上报；除 OPA 外无外部网络调用。
- ✅ 决策路径必须短、可预测；审计写库异步进行，不阻塞响应。
- ✅ 决策面挂掉不得阻断主流量（默认 `BEAVER_FAIL_MODE=open`）。

如果某个特性与上述约束冲突，先开 issue 讨论，不要直接提 PR。

## Review 与合并

- PR 需通过 `make test` 与 `make opa-test`；CI 会再跑一遍。
- 维护者会在 1~3 天内回复，较大改动可能讨论几轮。
- 合并方式：rebase 后快进，保持历史线性。
- 合并后请删除你的源分支，保持仓库整洁。

再次感谢你的时间。每一份贡献，无论大小，都会被认真对待。🦫
