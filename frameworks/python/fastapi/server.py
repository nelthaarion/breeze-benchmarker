"""FastAPI implementation of the eight benchmark routes.

The module exposes `app`, the ASGI entry point the platform's launcher serves
(one event-loop worker per CPU, exactly like every other language's launcher).
"""
import json
from typing import Any

from fastapi import FastAPI, Header, Query, Request, Response
from pydantic import BaseModel

app = FastAPI()


class CreateJsonInput(BaseModel):
    name: str
    values: list[int]


def _int(value: str | None, default: int = 0) -> int:
    try:
        return int(value) if value is not None else default
    except ValueError:
        return default


@app.get("/plaintext")
def plaintext() -> Response:
    return Response("Hello, World!", media_type="text/plain")


@app.get("/json")
def message() -> dict[str, Any]:
    return {"message": "Hello, World!"}


@app.get("/query")
def query(name: str = Query(default=""), age: str = Query(default="")) -> dict[str, Any]:
    return {"name": name, "age": _int(age)}


@app.get("/route/{id}")
def route(id: int) -> dict[str, int]:
    return {"id": id}


@app.post("/json")
def post_json(payload: CreateJsonInput) -> dict[str, Any]:
    return {"name": payload.name, "count": len(payload.values), "sum": sum(payload.values)}


@app.get("/headers")
def headers(response: Response, request: Request,
            x_bench_id: str | None = Header(default="", alias="X-Bench-Id"),
            x_bench_name: str | None = Header(default="", alias="X-Bench-Name")) -> dict[str, Any]:
    response.headers["X-Echo-Id"] = x_bench_id or ""
    return {"id": x_bench_id or "", "name": x_bench_name or ""}


# --- cached routes --------------------------------------------------------------------

# The complete plaintext payload, prepared before the server starts accepting requests
# (a module constant); the /cached-plaintext handler only replays it.
CACHED_PLAINTEXT = "Hello, World!"

# A bounded cache of complete serialized JSON responses. The key covers every input the
# /cached-query response depends on: the exact name and the parsed age, the same two
# parameters /query reads. One dict per worker process (the platform runs one event loop per
# CPU), so no lock is needed; one arbitrary entry is evicted when the capacity is reached,
# which bounds memory; the benchmark's ~256-key working set never reaches it.
QUERY_CACHE: dict[tuple[str, int], bytes] = {}
QUERY_CACHE_CAP = 8192


@app.get("/cached-plaintext")
def cached_plaintext() -> Response:
    return Response(CACHED_PLAINTEXT, media_type="text/plain")


@app.get("/cached-query")
def cached_query(name: str = Query(default=""), age: str = Query(default="")) -> Response:
    key = (name, _int(age))
    body = QUERY_CACHE.get(key)
    if body is None:
        # Miss: build the response exactly like /query does (same fields, same values),
        # keep the complete serialized body and replay it verbatim on the next hit.
        body = json.dumps({"name": name, "age": key[1]}, separators=(",", ":")).encode()
        if len(QUERY_CACHE) >= QUERY_CACHE_CAP:
            QUERY_CACHE.pop(next(iter(QUERY_CACHE)))  # bound the cache: drop one entry
        QUERY_CACHE[key] = body
    return Response(body, media_type="application/json")
