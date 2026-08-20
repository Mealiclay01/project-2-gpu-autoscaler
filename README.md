# 🚀 Dynamic GPU Autoscaler for vLLM using KEDA

Standard Kubernetes Horizontal Pod Autoscalers (HPA) scale based on CPU and RAM. For most web applications, this works perfectly. **For Large Language Models (LLMs), it fails completely.**

An idle vLLM instance allocated to a GPU already reserves 90%+ of your GPU VRAM for the KV-Cache the second it boots. To standard Kubernetes, it looks "full" when it is actually completely idle. 

When heavy concurrent load hits, CPU usage remains relatively flat, but the KV-Cache fragments and Queue Wait Times explode, causing Time-To-First-Token (TTFT) latency to degrade from 200ms to 8+ seconds while users stare at a loading screen.

This project solves this by scaling based on actual AI inference telemetry rather than generic hardware metrics.

## 🛠️ How it Works

Instead of looking at CPU or RAM, we engineered a custom autoscaling loop driven by **KEDA** (Kubernetes Event-driven Autoscaling) and a custom Prometheus exporter.

1. **vLLM Exporter:** A lightweight sidecar daemon extracts internal metrics directly from the vLLM engine:
   - `gpu_cache_usage_perc` (KV Cache saturation)
   - `num_requests_waiting` (Queue depth)
   - `time_to_first_token_seconds` (P95 TTFT latency)
2. **Pressure Index:** We combine these signals into a single custom Prometheus metric called `llm_kv_cache_pressure_index` (weighted at 60% cache, 40% queue depth).
3. **KEDA Triggers:** A KEDA `ScaledObject` monitors this metric and triggers an instantaneous scale-out deployment when the KV-Cache hits 80% saturation—adding new GPU replicas *before* the queue backs up.

## 📋 Architecture

```mermaid
flowchart TD
    Users((Concurrent Users)) -->|Burst Load| vLLM(vLLM Inference Pods)
    
    subgraph Kubernetes Cluster
        vLLM -->|Metrics| Exporter[Go Custom Exporter]
        Exporter -->|Pressure Index| Prom[(Prometheus)]
        Prom -->|PromQL Trigger| KEDA{KEDA Autoscaler}
        KEDA -.->|HPA Scale-Out| vLLM
    end
```

## 🚀 Getting Started

### 1. Build and Test
```sh
go test ./...
go vet ./...
make build
docker build -t project-2-gpu-autoscaler/exporter:dev .
```

### 2. GPU Deployment
Install Prometheus and KEDA, then deploy the autoscaler stack:
```sh
kubectl apply -k deploy/base
kubectl apply -f deploy/keda/scaledobject.yaml
kubectl apply -f monitoring/prometheus-rules.yaml
```

### 3. Mock Validation Environment
If you don't have access to a live GPU cluster, you can use the isolated Python mock profile for testing KEDA autoscaling logic:
```sh
docker build -t project-2-gpu-autoscaler/mock-vllm:dev deploy/mock
kubectl apply -k deploy/mock
```

You can then inject artificial load spikes to trigger the autoscaler:
```sh
kubectl -n ai-inference port-forward deploy/vllm-engine 8000:8000
curl -X POST localhost:8000/mock/pressure \
  -H 'content-type: application/json' \
  -d '{"cache":0.85,"waiting":5,"ttft":0.8}'
```

### 4. Chaos & Stress Testing
We include a `locustfile.py` to send burst concurrent requests (from 5 to 100 users) with long prompts to deliberately trigger KV cache fragmentation and test the autoscaling response time.
```sh
pip install locust
locust -f loadtest/locustfile.py --host http://localhost:8000
```
