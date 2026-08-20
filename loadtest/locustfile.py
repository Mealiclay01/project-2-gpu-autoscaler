import os

from locust import HttpUser, LoadTestShape, between, task

PROMPT = os.getenv(
    "LONG_PROMPT",
    "Explain the operational tradeoffs of GPU KV-cache utilization, queueing, and time-to-first-token. " * 180,
)
MODEL = os.getenv("MODEL_NAME", "meta-llama/Meta-Llama-3-8B-Instruct")

class BurstShape(LoadTestShape):
    stages = [(30, 5), (60, 25), (90, 50), (150, 100), (210, 10)]

    def tick(self):
        elapsed = self.get_run_time()
        for duration, users in self.stages:
            if elapsed < duration:
                return users, max(users, 1)
        return None

class InferenceUser(HttpUser):
    wait_time = between(0.05, 0.2)

    @task
    def complete(self):
        self.client.post(
            "/v1/chat/completions",
            json={
                "model": MODEL,
                "messages": [{"role": "user", "content": PROMPT}],
                "max_tokens": 128,
                "temperature": 0.1,
            },
            name="chat_completion",
            timeout=120,
        )
