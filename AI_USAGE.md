# AI Usage Notes

[中文说明](AI_USAGE_CN.md)

AI helped with:

- Breaking down the requirements into system boundary, reliability, failure handling, and evolution.
- Drafting an MVP architecture for a Go service.
- Designing the initial module layout and interfaces.
- Producing the first implementation of API handlers, file-backed store, provider renderer, worker loop, retry policy, and tests.
- Designing the effectively-once layer: delivery key, provider idempotency capability, delivery ledger, and ambiguous delivery state.

AI suggestions not adopted for the MVP:

- Starting with Kafka, RabbitMQ, or Pulsar.
- Building a full workflow engine.
- Promising strict exactly-once for arbitrary external HTTP APIs. The implemented version provides effectively-once only when the provider supports idempotency.
- Building a production admin UI in the first version.
- Adding multi-region deployment support.

Key human decisions:

- Use at-least-once as the baseline delivery semantic, and provide effectively-once business effects for providers that support idempotency keys.
- Add `delivery_key = provider:event_type:business_key` and a delivery ledger to deduplicate outbound delivery intent.
- Treat timeout on idempotent providers as `ambiguous` because the provider may have processed the request even when the response was lost.
- Use a file-backed store in this MVP to keep the code locally runnable without extra infrastructure.
- Keep storage behind an interface so PostgreSQL can be added later.
- Require preconfigured providers instead of accepting arbitrary target URLs.
- Keep the first version focused on reliability, retry, dead letter, and observability.
