# API 通知系统 MVP

[English README](README.md) | [AI 使用说明](AI_USAGE_CN.md)

这是一个使用 Go 实现的内部 HTTP 通知系统 MVP。

系统接收业务系统提交的外部通知请求，先将任务持久化，再由后台 Worker 异步投递到已配置的外部供应商 API，并提供重试、死信、状态查询和手工重放能力。

## 系统范围

这个 MVP 解决：

- 为业务系统提供统一的通知提交 API。
- 使用 `Idempotency-Key` 支持幂等提交。
- 使用本地文件持久化通知任务和投递尝试记录。
- 后台 Worker 异步投递通知。
- 按 provider 隔离 Worker 批次、并发和 QPS，避免单个供应商拖垮全局。
- 按 provider 熔断，在下游连续失败时快速失败并延迟重试。
- 对网络错误、超时、429、5xx 做指数退避重试。
- 对不可重试错误或超过重试上限的任务进入死信状态。
- 支持通知状态查询、多维指标暴露和死信手工重放。
- 支持按供应商配置 URL、Header、Body 模板、超时和重试策略。

这个 MVP 暂不解决：

- 不对任意外部 HTTP API 承诺 strict exactly-once；仅在 provider 明确支持幂等键时提供 effectively-once。
- 不处理内部业务系统和外部供应商之间的分布式事务。
- 不提供生产级管理后台。
- 不实现多区域容灾。
- 不允许调用方提交任意目标 URL，供应商必须提前配置。
- 不内置完整密钥管理能力。示例配置中使用占位符，生产环境应接入密钥系统。

## 架构概览

```text
业务系统
  -> POST /v1/notifications
  -> FileStore 持久化任务
  -> Delivery Worker 按 provider 分桶轮询到期任务
  -> Provider 级并发 / QPS / 熔断保护
  -> Provider Renderer 渲染 HTTP 请求
  -> 外部供应商 API
  -> 更新状态 / 重试 / 死信
```

存储层通过 `notification.Store` 接口隔离。MVP 使用 `FileStore`，因此本地无需安装数据库即可运行。后续生产化时，可以新增 PostgreSQL 实现，API 和 Worker 不需要大改。

## 本地运行

```bash
cd /Users/bytedance/api_go_code
go run ./cmd/server
```

默认配置：

- HTTP 地址：`:8080`
- Provider 配置：`config/providers.json`
- 数据文件：`data/notifications.json`
- 鉴权：默认关闭；设置 `AUTH_TOKEN` 后启用 Bearer Token 鉴权

可用环境变量：

```bash
ADDR=:8080
PROVIDER_CONFIG=config/providers.json
DATA_FILE=data/notifications.json
AUTH_TOKEN=
WORKER_POLL_INTERVAL=2s
WORKER_BATCH_SIZE=10
WORKER_CONCURRENCY=4
WORKER_LOCK_FOR=2m
DEFAULT_MAX_ATTEMPTS=6
```

## 提交通知

默认的 `crm` provider 指向服务内置的 debug sink，因此不依赖真实外部供应商也能在本地跑通完整链路。

```bash
curl -i -X POST http://localhost:8080/v1/notifications \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: subscription_paid:sub_123' \
  -d '{
    "provider": "crm",
    "event_type": "subscription_paid",
    "business_key": "sub_123",
    "payload": {
      "user_id": "u_10001",
      "plan": "pro",
      "paid_at": "2026-06-03T08:00:00Z"
    }
  }'
```

响应示例：

```json
{
  "duplicate": false,
  "notification_id": "ntf_xxx",
  "status": "pending"
}
```

如果使用相同的 `Idempotency-Key` 再次提交，服务会返回原来的 `notification_id`，并将 `duplicate` 标记为 `true`。

## 查询状态

```bash
curl http://localhost:8080/v1/notifications/ntf_xxx
```

响应中会包含通知任务状态和每一次投递尝试记录。

## 重放死信

只有 `dead_letter` 状态的任务可以重放。

```bash
curl -i -X POST http://localhost:8080/v1/notifications/ntf_xxx/replay
```

重放会把任务重新置为待投递状态，并保留历史尝试记录，便于审计和排障。

## 健康检查与指标

```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/metrics
curl http://localhost:8080/v1/stats
```

`/metrics` 使用 Prometheus 文本格式暴露指标，并按 provider、event_type、status_code、error_type 等维度拆分，便于定位“是哪个供应商、哪类事件、哪种错误”导致失败。

## Provider 配置

供应商配置位于 `config/providers.json`。

```json
{
  "name": "crm",
  "method": "POST",
  "url": "http://localhost:8080/debug/sink/crm",
  "headers": {
    "Content-Type": "application/json",
    "X-Notification-ID": "{{ .Job.ID }}"
  },
  "body_template": "{\"event_type\":\"{{ .Job.EventType }}\",\"payload\":{{ toJSON .Job.Payload }}}",
  "timeout_ms": 3000,
  "max_attempts": 6,
  "initial_delay_seconds": 2,
  "max_delay_seconds": 60,
  "retry_status_codes": [408, 429, 500, 502, 503, 504],
  "max_concurrency": 2,
  "rate_limit_per_second": 5,
  "circuit_breaker": {
    "failure_threshold": 3,
    "open_seconds": 20,
    "half_open_max_requests": 1
  },
  "idempotency": {
    "enabled": true,
    "header": "X-Idempotency-Key",
    "query_supported": false
  }
}
```

模板可使用的上下文：

- `.Job.ID`
- `.Job.Provider`
- `.Job.EventType`
- `.Job.BusinessKey`
- `.Job.IdempotencyKey`
- `.Job.DeliveryKey`
- `.DeliveryKey`
- `.Job.Payload`
- `toJSON` 辅助函数

如果 `idempotency.enabled = true`，系统会自动把稳定的 `delivery_key` 写入 `idempotency.header` 指定的出站 header。业务方入站提交的 `Idempotency-Key` 用于去重提交请求；出站 `delivery_key` 用于约束同一个 provider / event_type / business_key 的外部业务效果只发生一次。

## 高并发与稳定性增强

### Provider 级别隔离

Worker 不再只按全局批次拉任务，而是按 provider 分桶拉取到期任务。每个 provider 单轮最多拉取 `max_concurrency * 2` 条任务，并且不会超过全局 `WORKER_BATCH_SIZE`。

这样做的好处是：如果某个供应商堆积了大量失败任务，它不会占满整个 Worker 批次，其他供应商仍然可以继续投递。

执行阶段还会对每个 provider 单独限制：

- `max_concurrency`：该供应商最多同时投递多少个请求。
- `rate_limit_per_second`：该供应商每秒最多发出多少个请求。

这体现的是下游隔离思路：系统整体高并发时，不只看全局 Worker 数，还要避免慢供应商、坏供应商或限流供应商影响其他链路。

### 熔断器 Circuit Breaker

每个 provider 都有独立熔断器。

状态机：

```text
closed -> open -> half_open -> closed
```

行为：

- `closed`：正常投递，连续失败次数达到 `failure_threshold` 后进入 `open`。
- `open`：不再真实调用供应商 API，任务会被标记为跳过投递并延迟重试。
- `half_open`：熔断窗口结束后只放少量探测请求，由 `half_open_max_requests` 控制。
- 探测成功后恢复 `closed`，探测失败后重新进入 `open`。

熔断器只把网络错误、超时、429、5xx 等可归因于下游不稳定的错误计入连续失败；模板渲染错误、请求构造错误这类本地配置问题不会触发熔断。

### 可观测性

`/metrics` 暴露 Prometheus 文本格式指标，包括：

- `notification_accepted_total{provider,event_type}`
- `notification_delivery_attempt_total{provider,result,status_code,error_type}`
- `notification_retry_scheduled_total{provider,event_type,error_type}`
- `notification_dead_letter_total{provider,event_type,error_type}`
- `notification_delivery_skipped_total{provider,error_type}`
- `notification_delivery_latency_seconds_count/sum/max{provider}`
- `notification_job_lag_seconds_count/sum/max{provider}`
- `notification_rate_limit_wait_seconds_count/sum/max{provider}`
- `notification_worker_inflight_jobs{provider}`
- `notification_provider_circuit_state{provider,state}`
- `notification_provider_circuit_blocked_total{provider}`

这些指标对应真实排障问题：

- `job_lag` 变大，说明 Worker 处理不过来或某 provider 被限流。
- `delivery_latency` 变大，说明供应商响应变慢。
- `circuit_state` 进入 open，说明系统正在保护自身和下游。
- `dead_letter_total` 增长，说明自动重试已经无法恢复，需要人工介入。

## 可靠性设计

本系统默认投递语义是至少一次；当 provider 明确支持幂等键时，可以达到业务效果上的 effectively-once。

严格意义上，对任意外部 HTTP API 无法单方面保证 exactly-once。原因是外部 HTTP 调用存在天然的不确定性：供应商可能已经收到并处理请求，但响应在网络中丢失，或者调用方等待超时。在这种情况下，通知系统无法可靠地区分“对方没有收到”和“对方已经处理但响应失败”。

因此本项目采用更诚实的设计：

- 内部通过 `delivery_key = provider:event_type:business_key` 唯一约束，避免同一业务投递意图创建多份任务。
- 出站请求对支持幂等的 provider 自动携带 `X-Idempotency-Key: <delivery_key>`。
- 每个 `delivery_key` 都有 delivery ledger，记录 pending / in_flight / delivered / ambiguous / failed。
- 如果请求超时且 provider 支持幂等，任务会进入 `ambiguous` 状态，而不是简单当作失败。
- 如果 provider 支持查询确认，可配置 `idempotency.query_supported` 和 `query_url`，后续会先查询该 `delivery_key` 是否已被处理；确认成功则标记 delivered，确认不存在才继续重试。
- 如果 provider 不支持幂等，本系统不会宣称 exactly-once，只能按至少一次语义处理。

重复投递风险通过以下方式控制：

- 入站请求要求携带 `Idempotency-Key`，避免业务系统重复提交造成重复任务。
- 出站请求携带基于 `delivery_key` 的 `X-Idempotency-Key`，方便供应商侧实现幂等。
- 每次投递尝试都会记录状态码、错误类型、耗时和时间。
- 查询通知状态时会返回 `ledger`，用于排查该 delivery key 的投递账本状态。
- 重试次数有上限，超过上限进入死信。

默认重试策略：

- 网络错误、超时、408、429、5xx 会重试。
- 大多数 4xx 默认不重试。
- 不可重试错误或超过最大尝试次数后进入 `dead_letter`。

## 测试

```bash
go test ./...
```

当前测试覆盖：

- 文件存储的幂等创建、到期任务锁定和状态更新。
- `delivery_key` 级别去重和 delivery ledger 状态更新。
- 按 provider 过滤到期任务，验证批次隔离基础能力。
- Provider 模板渲染。
- 重试错误分类和退避时间边界。
- 熔断器 open / half-open / close 状态转换。

## 后续演进

- 将 `FileStore` 替换为 PostgreSQL，并使用 `SELECT FOR UPDATE SKIP LOCKED` 抢占任务。
- 增加按 provider 维度的限流和熔断。
- 接入密钥管理系统，避免凭证写入配置文件。
- 在吞吐增长后引入 MQ，拆分 API 接收和 Worker 投递。
- 增加死信搜索、批量重放和配置审核后台。
