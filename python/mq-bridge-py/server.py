"""mq-bridge benchmark HTTP workload implementation."""
from __future__ import annotations
import os
import tempfile
from urllib.parse import parse_qs
from mq_bridge import Message, Route

LISTEN = os.environ.get("MQB_LISTEN", "0.0.0.0:3000")
TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}
CONFIG = f"""
routes:
  the-benchmarker:
    concurrency: 1
    batch_size: 512
    input:
      http:
        url: "{LISTEN}"
        concurrency_limit: 65536
        internal_buffer_size: 16384
        inline_response_fast_path: true
    output:
      response: {{}}
"""

def handle(message: Message) -> Message:
    method = message.metadata.get("http_method", "")
    path = message.metadata.get("http_path", "")
    query = parse_qs(message.metadata.get("http_query", ""))
    if method == "GET" and path == "/":
        return Message(b"")
    if method == "GET" and path.startswith("/user/"):
        return Message(path[6:].encode())
    if method == "POST" and path == "/user":
        return Message(b"")
    if method == "GET" and path == "/bench/plaintext":
        return Message(TEXT, {"content-type": "text/plain"})
    if method == "POST" and path == "/bench/json":
        return Message(message.body, {"content-type": "application/json"})
    if method == "GET" and path == "/bench/query":
        return Message(query.get("seed", [""])[0].encode())
    if method == "GET" and path.startswith("/bench/path/"):
        return Message(path[len("/bench/path/"):].encode())
    if method == "GET" and path == "/bench/cached/plaintext":
        return Message(TEXT, {"content-type": "text/plain"})
    if method == "GET" and path == "/bench/cached/query":
        value = CACHE.get(query.get("key", [""])[0])
        return Message(value or b"")
    return Message(b"Not Found", {"http_status_code": "404"})

def main() -> None:
    with tempfile.NamedTemporaryFile("w", suffix=".yaml", delete=False) as handle_file:
        handle_file.write(CONFIG)
        config_path = handle_file.name
    Route.from_yaml(config_path, "the-benchmarker").with_handler(handle).run()

if __name__ == "__main__":
    main()
