---
name: Bug report
about: Something in the exporter, manifests or scaling behaves wrong
title: "[bug] "
labels: bug
---

**What happened**

**What you expected**

**How to reproduce**
1.
2.

**Environment**
- vLLM version:
- Kubernetes version and distro:
- KEDA version:
- Prometheus setup (kube-prometheus-stack release name, namespace):
- Mock mode or real GPU:

**Exporter output**
```
curl -s <exporter>:8080/metrics | grep llm_
```

**Logs** (exporter container, KEDA operator)
