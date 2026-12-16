# vLLM GPU Autoscaler: KEDA scaling on KV-cache pressure, not CPU

Scale vLLM inference pods on Kubernetes from the signals that actually saturate an LLM server: KV-cache usage and request queue depth.

[![CI](https://github.com/Mealiclay01/project-2-gpu-autoscaler/actions/workflows/ci.yml/badge.svg)](https://github.com/Mealiclay01/project-2-gpu-autoscaler/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.22-00ADD8?logo=go&logoColor=white)](go.mod)
[![KEDA](https://img.shields.io/badge/KEDA-ScaledObject-326CE5?logo=kubernetes&logoColor=white)](deploy/keda/scaledobject.yaml)
[![vLLM](https://img.shields.io/badge/vLLM-OpenAI%20server-black)](deploy/base/vllm.yaml)
[![Stars](https://img.shields.io/github/stars/Mealiclay01/project-2-gpu-autoscaler?style=social)](https://github.com/Mealiclay01/project-2-gpu-autoscaler/stargazers)

![Grafana dashboard from a mock-mode run: pressure index rises from 0.15 to 0.71 and KEDA scales vLLM from 1 to 2 replicas](grafana_screenshot.png)

## Why this exists

A Kubernetes HPA scales on CPU and memory. Those are the wrong signals for an LLM server:

- vLLM pre-allocates most of the GPU's memory for its KV-cache at startup (`--gpu-memory-utilization 0.90` in this repo), so memory looks "full" even when the server is idle.
- Under a burst of long prompts, the GPU work piles up in the KV-cache and the request queue, while host CPU stays flat. Users feel it as a slow first token.

So the autoscaler has to watch vLLM itself. This project adds a small Go exporter next to vLLM, turns its metrics into one bounded pressure score, and lets KEDA scale on that score.

## Architecture

```mermaid
flowchart LR
    Users((Clients)) -->|/v1/chat/completions| VLLM

    subgraph Pod["vllm-engine pod (ai-inference)"]
        VLLM["vLLM OpenAI server<br/>:8000/metrics"]
        EXP["Go metrics-exporter sidecar<br/>:8080/metrics"]
        EXP -->|scrape every 5s| VLLM
    end

    EXP -->|ServiceMonitor, 5s| PROM[(Prometheus)]
    PROM -->|PrometheusRule alerts| ALERT[Alertmanager]
    PROM -->|PromQL| KEDA{KEDA ScaledObject}
    KEDA -->|HPA: 1 to 8 replicas| Pod
    PROM --> GRAF[Grafana dashboard]
```

## How it works

1. **Exporter sidecar** (`cmd/exporter`, standard library only). It scrapes vLLM's Prometheus endpoint and reads three metrics, with names set by env vars because vLLM has renamed them across releases:
   - `vllm:gpu_cache_usage_perc`: KV-cache saturation
   - `vllm:num_requests_waiting`: queue depth
   - `vllm:time_to_first_token_seconds`: TTFT. If only the histogram is present, the exporter computes p95 from its buckets.
2. **Pressure index** (`internal/metrics`). `llm_kv_cache_pressure_index = 0.6 × cache usage + 0.4 × (waiting / QUEUE_CAPACITY)`, clamped to 0–1. With `QUEUE_CAPACITY=10`, 85% cache and 5 waiting requests gives **0.71**.
3. **KEDA triggers** (`deploy/keda/scaledobject.yaml`). Two Prometheus triggers, polled every 5s:
   - pressure index above **0.80** (active from 0.60)
   - total waiting requests above **4** (active from 1)
4. **Scaling behavior**. Scale-up has no stabilization window and can double the pods every 15s. Scale-down waits 300s, so a GPU replica isn't torn down between bursts.
5. **TTFT** is exported as an EMA (`llm_ttft_p95_ema_seconds`) for dashboards and alerts. It is not part of the scaling decision.

Exported metrics:

| Metric | Meaning |
| --- | --- |
| `llm_kv_cache_pressure_index` | Weighted cache + queue pressure, 0–1 |
| `llm_queue_pressure_ratio` | `waiting / QUEUE_CAPACITY`, 0–1 |
| `llm_ttft_p95_ema_seconds` | EMA of p95 time to first token |
| `llm_vllm_gpu_cache_usage_ratio` | Raw KV-cache usage from vLLM |
| `llm_vllm_requests_waiting` | Raw queue depth from vLLM |
| `llm_exporter_scrape_success` / `llm_exporter_scrape_errors_total` | Exporter health |

## Quick start: 30 seconds, no GPU, no cluster

Run the exporter against the bundled mock vLLM server on your laptop:

```sh
git clone https://github.com/Mealiclay01/project-2-gpu-autoscaler.git
cd project-2-gpu-autoscaler

python3 deploy/mock/mock_server.py &                         # fake vLLM on :8000
VLLM_METRICS_URL=http://127.0.0.1:8000/metrics go run ./cmd/exporter &   # exporter on :8080

curl -s localhost:8080/metrics | grep llm_kv_cache_pressure_index      # 0.15

# simulate a burst: 85% KV-cache, 5 waiting requests
curl -X POST localhost:8000/mock/pressure \
  -H 'content-type: application/json' \
  -d '{"cache":0.85,"waiting":5,"ttft":0.8}'

sleep 6; curl -s localhost:8080/metrics | grep llm_kv_cache_pressure_index   # 0.71
```

## Run it on Kubernetes

### Mock mode (any cluster, no GPU)

The `deploy/mock` overlay swaps vLLM for the mock server and removes the GPU request, so you can test the full KEDA loop on kind or minikube.

```sh
# Prometheus Operator + KEDA (the ScaledObject expects the release name "prometheus-server" in "monitoring")
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm repo add kedacore https://kedacore.github.io/charts
helm install prometheus-server prometheus-community/kube-prometheus-stack -n monitoring --create-namespace
helm install keda kedacore/keda -n keda --create-namespace

docker build -t project-2-gpu-autoscaler/exporter:dev .
docker build -t project-2-gpu-autoscaler/mock-vllm:dev deploy/mock
# on kind: kind load docker-image project-2-gpu-autoscaler/exporter:dev project-2-gpu-autoscaler/mock-vllm:dev

kubectl apply -k deploy/mock
kubectl apply -f monitoring/prometheus-rules.yaml

kubectl -n ai-inference port-forward deploy/vllm-engine 8000:8000 &
curl -X POST localhost:8000/mock/pressure -H 'content-type: application/json' \
  -d '{"cache":0.85,"waiting":5,"ttft":0.8}'
kubectl -n ai-inference get hpa,pods -w
```

### Real GPUs

Needs NVIDIA GPUs exposed as `nvidia.com/gpu` (for example through the NVIDIA GPU Operator).

```sh
kubectl apply -k deploy/base                       # vLLM + exporter sidecar + ServiceMonitor
kubectl apply -f deploy/keda/scaledobject.yaml
kubectl apply -f monitoring/prometheus-rules.yaml
```

Set the model and memory settings in `deploy/base/vllm-config.yaml` (default: `meta-llama/Meta-Llama-3-8B-Instruct`, `GPU_MEMORY_UTILIZATION=0.90`, `MAX_MODEL_LEN=4096`). If your Prometheus isn't the `prometheus-server` release in `monitoring`, change `serverAddress` in the ScaledObject.

### Load test

`loadtest/locustfile.py` ramps from 5 to 100 users with long prompts against `/v1/chat/completions`:

```sh
pip install -r requirements.txt
locust -f loadtest/locustfile.py --host http://localhost:8000
```

### Grafana

Import `monitoring/grafana-dashboard.json` (or use `monitoring/grafana-provisioning.yaml`) for pressure index, KEDA replica count and raw cache/queue panels.

## Configuration

| Env var | Default | Purpose |
| --- | --- | --- |
| `VLLM_METRICS_URL` | `http://127.0.0.1:8000/metrics` | vLLM metrics endpoint |
| `LISTEN_ADDR` | `:8080` | Exporter listen address |
| `CACHE_METRIC` | `vllm:gpu_cache_usage_perc` | KV-cache metric name |
| `QUEUE_METRIC` | `vllm:num_requests_waiting` | Queue metric name |
| `TTFT_METRIC` | `vllm:time_to_first_token_seconds` | TTFT metric or histogram base name |
| `QUEUE_CAPACITY` | `10` | Waiting requests that count as a full queue |
| `EMA_ALPHA` | `0.3` | Smoothing for the TTFT EMA |
| `SCRAPE_INTERVAL_SECONDS` | `5` | Exporter scrape interval |

## Use cases

- Self-hosted LLM APIs where GPU replicas are expensive and must follow real demand
- Bursty internal assistants or RAG backends that sit idle most of the day
- Teams moving inference off managed APIs to their own Kubernetes or bare-metal GPUs
- A reference for writing custom KEDA metrics for any workload where CPU isn't the bottleneck

## Benchmarks

`[TODO]` Before/after numbers on a real GPU (TTFT p95 and queue depth under the Locust ramp, CPU-based HPA vs this autoscaler). The screenshot above is from mock mode only.

## Repository layout

```text
cmd/exporter/          Go exporter (HTTP server, scrape loop, /metrics, /healthz)
internal/metrics/      Prometheus text parser, histogram p95, pressure index, tests
deploy/base/           Namespace, vLLM Deployment + exporter sidecar, Services, ServiceMonitor
deploy/keda/           KEDA ScaledObject
deploy/mock/           Mock vLLM server and no-GPU overlay
monitoring/            PrometheusRule, Grafana dashboard and provisioning
loadtest/              Locust burst test
```

## Development

```sh
go vet ./...
go test ./...
make build          # bin/exporter
```

See [CONTRIBUTING.md](CONTRIBUTING.md).

## Production support

I built this as part of my work on self-hosted AI infrastructure. If your team runs vLLM or other GPU inference on Kubernetes or bare metal and needs help with autoscaling, GPU cost or the move off managed APIs, see [anasrhimi.tech](https://anasrhimi.tech/hire/kubernetes-talos) for consulting and retainers.

Built by [Anas Rhimi](https://anasrhimi.tech) · [LinkedIn](https://linkedin.com/in/anas-rhimi)

## License

[MIT](LICENSE)
