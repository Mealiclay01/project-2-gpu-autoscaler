import json
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

state = {"cache": float(os.getenv("MOCK_CACHE", "0.25")), "waiting": float(os.getenv("MOCK_WAITING", "0")), "ttft": float(os.getenv("MOCK_TTFT", "0.2"))}
lock = threading.Lock()

class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/health":
            self.send_response(200)
            self.end_headers()
            return
        if self.path == "/metrics":
            with lock:
                body = (f'vllm:gpu_cache_usage_perc {state["cache"]}\n'
                        f'vllm:num_requests_waiting {state["waiting"]}\n'
                        f'vllm:time_to_first_token_seconds {state["ttft"]}\n').encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain; version=0.0.4")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        self.send_error(404)

    def do_POST(self):
        if self.path == "/mock/pressure":
            length = int(self.headers.get("Content-Length", "0"))
            payload = json.loads(self.rfile.read(length) or b"{}")
            with lock:
                for key in state:
                    if key in payload:
                        state[key] = float(payload[key])
            self.send_response(204)
            self.end_headers()
            return
        if self.path == "/v1/chat/completions":
            body = b'{"id":"mock","choices":[{"message":{"role":"assistant","content":"mock response"}}]}'
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        self.send_error(404)

    def log_message(self, *_):
        return

ThreadingHTTPServer(("0.0.0.0", 8000), Handler).serve_forever()
