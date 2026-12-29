# KEDA Cost Scaler

[![Go Version](https://img.shields.io/github/go-mod/go-version/rahmankhanjohn/keda-cost-scaler)](https://github.com/rahmankhanjohn/keda-cost-scaler)
[![License](https://img.shields.io/github/license/rahmankhanjohn/keda-cost-scaler)](LICENSE)
[![Release](https://img.shields.io/github/v/release/rahmankhanjohn/keda-cost-scaler)](https://github.com/rahmankhanjohn/keda-cost-scaler/releases)
[![Build](https://img.shields.io/github/actions/workflow/status/rahmankhanjohn/keda-cost-scaler/ci.yml)](https://github.com/rahmankhanjohn/keda-cost-scaler/actions)

A [KEDA](https://keda.sh/) external metric scaler that scales based on **cost metrics** from OpenCost or Prometheus.

## Why this exists

Most autoscaling is based on request rate, CPU, or memory. But the real question ops teams ask is: *"What is this costing us per hour?"* When cost exceeds a threshold, you want to scale out to add capacity (or scale in to save money). This scaler answers that question directly.

Inspired by the "build from your own problem" philosophy — the people who get paged build the best tools.

## How it works

The scaler queries a cost endpoint (OpenCost API or Prometheus) using a PromQL query, sums the cost values, and exposes them as a KEDA external metric. The Horizontal Pod Autoscaler (HPA) then scales based on the cost value.

### This repo is the engine. The recipes live in [keda-cost-kit](https://github.com/rahmankhanjohn/keda-cost-kit).

| | Here (keda-cost-scaler) | [keda-cost-kit](https://github.com/rahmankhanjohn/keda-cost-kit) |
|---|---|---|
| What it is | The gRPC external scaler binary — deploy it | ScaledObject recipes, Grafana dashboard, FinOps guardrails — copy them |
| Contains | Go source, configuration reference | Runnable YAML: cost ceiling, consumer density, GPU spend gate |
| You need it | Always (it serves the metric) | When wiring recipes on top |

Start with the kit's [quickstart](https://github.com/rahmankhanjohn/keda-cost-kit#quickstart-3-minutes) — it includes the deployment manifest for this scaler plus the recipes that consume it.

## Configuration

| Flag | Env | Default | Description |
|------|-----|---------|-------------|
| `--query-endpoint` | `COST_QUERY_ENDPOINT` | (required) | OpenCost/Prometheus API endpoint |
| `--query` | `COST_QUERY` | (required) | PromQL query to fetch cost metrics |
| `--cost-threshold` | `COST_THRESHOLD` | `100.0` | Cost threshold in USD/hour to scale out |
| `--activation-cost` | `COST_ACTIVATION_COST` | `10.0` | Activation cost below which to scale to zero |
| `--namespace` | `COST_NAMESPACE` | `""` | Kubernetes namespace to filter by |
| `--group-by` | `COST_GROUP_BY` | `namespace` | Label to group costs by |
| `--config` | `COST_CONFIG` | `""` | Path to JSON config file |

### Example config JSON

```json
{
  "query_endpoint": "http://opencost.opencost:9090",
  "query": "sum(opencost_cluster_cpu_cost) by (namespace)",
  "cost_threshold": 100.0,
  "activation_cost": 10.0,
  "namespace": "production",
  "group_by": "namespace"
}
```

## Build

```bash
go build -o keda-cost-scaler ./cmd/
```

## Test

```bash
go test ./...
```

## License

MIT License
