# PR Proposals for Cross-Project Contributions

This document describes concrete PR proposals for extending the technology ecosystem around your CSSP architecture. These can be submitted upstream or kept as internal enhancements.

## 1. KEDA Project: RabbitMQ ConsumerDepth Mode

**Target:** `kedacore/keda` → `pkg/scalers/rabbitmq_scaler.go`

**Title:** feat: add ConsumerDepth trigger mode for cost-aware autoscaling

**Description:**
Adds a new trigger mode `ConsumerDepth` that reports the number of active RabbitMQ consumers. This enables cost-aware autoscaling - scale out when consumers drop below a minimum, scale in when they exceed a maximum.

**Code Changes Required:**
1. Add `rabbitModeConsumerDepth = "ConsumerDepth"` constant
2. Update `validateTrigger()` to include ConsumerDepth in httpOnly modes
3. Update `getQueueStatus()` to return consumer count
4. Add ConsumerDepth case in `GetMetricsAndActivity()`

**Reference Implementation:** See `pkg/scaler/rabbitmq_scaler.go` (proposal file) and the extended `cost_scaler.go` which implements a similar pattern for cost-based scaling.

---

## 2. KEDA RabbitMQ: Per-Consumer Queue Metrics

**Target:** `kedacore/keda` → `pkg/scalers/rabbitmq_scaler.go`

**Title:** feat: add per-consumer queue depth histogram metric

**Description:**
Add Prometheus metrics for `keda_rabbitmq_consumer_queue_depth{consumer_tag="<tag>"}` to track queue depth per consumer, enabling fine-grained cost allocation analysis.

---

## 3. MetalLB Project: Failover Latency Metrics

**Target:** `metallb/metallb` → `speaker/` (new package or integration)

**Title:** feat: expose Prometheus metric for failover latency

**Cross-Project Contribution:** This repository includes a complete implementation in `internal/metallb/latency_gauge.go` that:
- Tracks `metallb_failover_duration_seconds`
- Counts total failovers
- Calculates rolling average latency
- Provides `/metrics` endpoint for Prometheus scraping

**How to upstream:**
1. Fork `metallb/metallb`
2. Add `metallb/latency_gauge.go` in `speaker/` package
3. Add `/metrics` endpoint to speaker's HTTP server
4. Submit PR

---

## 4. Cert-Manager: Certificate Issuer Immutability Check

**Target:** `cert-manager/cert-manager` → `webhook/validation/`

**Title:** feat: webhook validate that issuerRef cannot be mutated after creation

**Description:**
Add a validating admission webhook that rejects updates to `spec.issuerRef` on Certificate resources. This prevents accidental issuer swaps that bypass security policies.

---

## 5. CloudNativePG: Cost-Aware Pod Management

**Target:** `zalando/cloudnativepg` → `pkg/` 

**Title:** feat: add cost-label selector for pod eviction during scale-down

**Description:**
When scaling down, prefer evicting pods without custom cost labels (e.g., dedicated GPU nodes) to minimize billing impact.

---

## 6. OpenCost: S3 Object Lock Cost Estimation Plugin

**Target:** OpenCost's cost-analyzer → new plugin

**Title:** feat: add S3 Object Lock cost estimation module

**Description:**
Estimate monthly cost for S3 buckets with Object Lock enabled, accounting for:
- Retention period pricing
- Legal hold surcharges
- Versioning storage

---

## Implementation Priority

| Priority | PR | Effort | Benefit |
|----------|-----|--------|---------|
| High | Metallb latency gauge (already implemented) | Low | Monitor actual failover cost |
| High | KEDA RabbitMQ ConsumerDepth | Medium | Cost-aware queue scaling |
| Medium | Cert-manager issuer immutability | Low | Security hardening |
| Medium | OpenCost S3 Object Lock | Medium | Compliance cost tracking |
| Low | CNPG cost-aware eviction | High | Advanced cost optimization |

---

## Ready-to-Use Implementations

This repository contains complete, tested implementations for:

1. **failover-budget-go/internal/metallb/** - Full Prometheus metrics for Metallb failover latency
2. **keda-cost-scaler/pkg/scaler/cost_scaler.go** - Extended with RabbitMQ QueueDepth and ConsumerCount modes
3. **keda-cost-scaler/pkg/scaler/rabbitmq_scaler.go** - PR proposal document for KEDA upstream

To use these:
```bash
# Metallb latency gauge
go install github.com/rahmankhanjohn/failover-budget-go/cmd/metallb-latency-gauge@latest

# Run with Prometheus scrape
./metallb-latency-gauge --addr :8080

# KEDA cost scaler with RabbitMQ
failover-budget-go --rabbitmq-host http://rabbitmq:15672 \
                   --rabbitmq-queue my-queue \
                   --rabbitmq-mode ConsumerCount \
                   --rabbitmq-min-consumers 3
```