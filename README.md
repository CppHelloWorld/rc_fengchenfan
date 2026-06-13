# API Notification MVP

[中文说明](README_CN.md) | [AI usage notes](AI_USAGE.md)

This repository is a Go MVP for an internal HTTP notification service.

The service accepts notification requests from internal business systems, stores them durably, and delivers them to configured external providers with retry and dead-letter handling.

## Scope

This MVP solves:

- A unified HTTP API for business systems to submit notification intent.
- Idempotent submission using `Idempotency-Key`.
- Durable local file storage for jobs and delivery attempts.
- Background delivery workers.
- Provider-level batch isolation, concurrency limits, rate limits, and circuit breakers.
- Retry with exponential backoff and jitter.
- Dead-letter status after retry exhaustion or non-retryable failures.
- Status query, dimensional metrics, and manual replay for dead-letter jobs.
- Provider-specific URL, headers, body template, timeout, and retry policy.

This MVP intentionally does not solve:

- Strict exactly-once for arbitrary external HTTP APIs. Effectively-once is provided only when the provider explicitly supports idempotency keys.
- Distributed transactions across internal systems and external providers.
- A production admin UI.
- Multi-region disaster recovery.
- Arbitrary URL submission by callers. Providers must be preconfigured.
- Full secret management. The example config uses placeholders; production should use secret references.

## Architecture

```text
Business System
  -> POST /v1/notifications
  -> FileStore durable job record
  -> Delivery Worker polls due jobs per provider
  -> Provider-level concurrency / QPS / circuit-breaker protection
  -> Provider renderer builds HTTP request
  -> External provider API
  -> status update / retry / dead letter
```

The storage layer is behind `notification.Store`. The MVP uses `FileStore` so it runs locally without external services. A production version can add a PostgreSQL implementation using the same interface.

## Run

```bash
cd /Users/bytedance/api_go_code
go run ./cmd/server
```

Default settings:

- HTTP address: `:8080`
- Provider config: `config/providers.json`
- Data file: `data/notifications.json`
- Auth: disabled unless `AUTH_TOKEN` is set

Environment variables:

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

## Submit a Notification

The default provider config points to the service's built-in debug sink, so this request can be tested locally without an external vendor.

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

Response:

```json
{
  "duplicate": false,
  "notification_id": "ntf_xxx",
  "status": "pending"
}
```

If the same `Idempotency-Key` is submitted again, the service returns the original notification id with `duplicate: true`.

## Query Status

```bash
curl http://localhost:8080/v1/notifications/ntf_xxx
```

The response includes the notification state and delivery attempts.

## Replay Dead Letters

Only jobs in `dead_letter` can be replayed.

```bash
curl -i -X POST http://localhost:8080/v1/notifications/ntf_xxx/replay
```

## Metrics and Health

```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/metrics
curl http://localhost:8080/v1/stats
```

## Provider Configuration

Providers are configured in `config/providers.json`.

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

Template context:

- `.Job.ID`
- `.Job.Provider`
- `.Job.EventType`
- `.Job.BusinessKey`
- `.Job.IdempotencyKey`
- `.Job.DeliveryKey`
- `.DeliveryKey`
- `.Job.Payload`
- `toJSON` helper

When `idempotency.enabled = true`, the service automatically injects the stable `delivery_key` into the configured outbound idempotency header. The inbound `Idempotency-Key` deduplicates caller submissions; the outbound `delivery_key` deduplicates the business effect for one provider/event/business key.

## High-Concurrency and Stability Features

Provider isolation:

- Workers poll due jobs per provider instead of letting one provider fill the entire global batch.
- Each provider has its own `max_concurrency`.
- Each provider has its own token-bucket `rate_limit_per_second`.

Circuit breaker:

- Each provider has an independent `closed -> open -> half_open -> closed` circuit breaker.
- Retryable downstream failures such as network errors, timeouts, 429, and 5xx count toward the breaker.
- Local configuration problems such as render errors do not open the breaker.
- Open circuits skip the HTTP call and schedule a later retry without consuming the normal delivery attempt budget.

Observability:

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

## Reliability Decisions

The default delivery semantic is at-least-once. For providers that explicitly support idempotency keys, the service can provide effectively-once business effects.

Strict exactly-once cannot be guaranteed unilaterally for arbitrary external HTTP APIs. HTTP delivery has an unavoidable ambiguous case: the provider may receive and process the request, but the response may be lost or time out.

This implementation handles that honestly:

- `delivery_key = provider:event_type:business_key` deduplicates one business delivery intent.
- Outbound calls to idempotent providers automatically carry `X-Idempotency-Key: <delivery_key>`.
- A delivery ledger tracks `pending / in_flight / delivered / ambiguous / failed`.
- Timeouts for idempotent providers move the job into `ambiguous` instead of treating it as a normal failure.
- If the provider supports idempotency queries, the worker checks whether the `delivery_key` has already been processed before retrying.
- Providers without idempotency support remain at-least-once; the service does not claim exactly-once for them.

Duplicate delivery risk is managed by:

- Requiring inbound `Idempotency-Key`.
- Sending outbound `X-Idempotency-Key` based on `delivery_key`.
- Recording every delivery attempt.
- Returning the delivery ledger in notification status queries.
- Making retries explicit and bounded.

Retry policy:

- Retry network errors, timeouts, 408, 429, and 5xx.
- Do not retry most 4xx by default.
- Move to `dead_letter` after max attempts or non-retryable failures.

## Test

```bash
go test ./...
```

## Future Evolution

- Replace `FileStore` with PostgreSQL using `SELECT FOR UPDATE SKIP LOCKED`.
- Add provider-level circuit breaker and rate limiting.
- Add secret manager integration for provider credentials.
- Move from DB polling to a message queue when throughput requires it.
- Add an admin UI for dead-letter search and batch replay.
