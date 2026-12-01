"""Platform-owned HTTP layer shared by every Python ORM (stdlib http.server, no framework).

It parses the request, calls exactly one store method and writes the contract's JSON.

Store contract: ``create({"url": ..., "poolSize": ...})`` returns the data-access object (a class
instance, or a mapping of the methods) exposing

    single(id)                  -> {"id","name","email","country","age"} | None
    multiple(limit, offset)     -> [{"id","name","email","country","age"}]
    complex(country, min_views) -> [{"id","title","views","author","comment_count"}]
    insert(user)                -> new id
    bulk_insert(users)          -> number of rows inserted
    update(user_id)             -> number of rows updated
    remove(id)                  -> number of rows deleted
    relations(user_id)          -> {"id","name","email","country","age",
                                     "posts":[{"id","title","comments":[{"id","body"}]}]} | None

The store methods are synchronous and must be safe to call from several driver threads.
"""
import json
import os
import re
import select
import socket
import types
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, urlparse

import direct

_queries = json.loads((Path(__file__).parent / "queries.json").read_text())["endpoints"]


def sql(endpoint, name):
    """Canonical statement (placeholders $1, $2, ...) of an ORM endpoint. ORMs that run a query
    through their raw-SQL facility must use this text; the engine verifies against PostgreSQL
    that every ORM executes the same queries."""
    for stmt in _queries.get(endpoint, []):
        if stmt["name"] == name:
            return stmt["sql"]
    raise KeyError("unknown canonical query %s/%s" % (endpoint, name))


def qmarks(text):
    """$1, $2, ... -> ? (canonical SQL uses each parameter once, in order)."""
    return re.sub(r"\$\d+", "?", text)


def named(text):
    """$1, $2, ... -> :p1, :p2, ... for APIs that use named placeholders (each parameter once)."""
    return re.sub(r"\$(\d+)", r":p\1", text)


def _int(value, default):
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


class _Routes:
    def __init__(self, store):
        self.store = store
        self.busy = False

    def _query(self, handler):
        return parse_qs(urlparse(handler.path).query)

    def single(self, handler):
        q = self._query(handler)
        user = self.store.single(_int(q.get("id", [0])[0], 0))
        if user is None:
            return 404, {"error": "not found"}
        return 200, user

    def multiple(self, handler):
        q = self._query(handler)
        limit = _int(q.get("limit", [20])[0], 20)
        if limit < 1 or limit > 100:
            limit = 20
        offset = _int(q.get("offset", [0])[0], 0)
        return 200, {"items": self.store.multiple(limit, max(offset, 0))}

    def complex(self, handler):
        q = self._query(handler)
        country = q.get("country", [""])[0]
        rows = self.store.complex(country, _int(q.get("min_views", [900])[0], 900))
        return 200, {"items": [
            {"post_id": r["id"], "title": r["title"], "views": r["views"],
             "author": r["author"], "comment_count": r["comment_count"]} for r in rows]}

    def insert(self, handler):
        body = json.loads(handler.body_json() or "{}")
        return 201, {"id": self.store.insert(
            {"name": body.get("name"), "email": body.get("email"),
             "country": body.get("country"), "age": body.get("age")})}

    def bulk_insert(self, handler):
        body = json.loads(handler.body_json() or "{}")
        users = [{"name": u.get("name"), "email": u.get("email"),
                  "country": u.get("country"), "age": u.get("age")} for u in body.get("users", [])]
        return 201, {"inserted": self.store.bulk_insert(users)}

    def update(self, handler):
        body = json.loads(handler.body_json() or "{}")
        return 200, {"updated": self.store.update(_int(body.get("user_id"), 0))}

    def remove(self, handler):
        q = self._query(handler)
        return 200, {"deleted": self.store.remove(_int(q.get("id", [0])[0], 0))}

    def relations(self, handler):
        q = self._query(handler)
        user = self.store.relations(_int(q.get("user_id", [0])[0], 0))
        if user is None:
            return 404, {"error": "not found"}
        return 200, user

    def run_direct(self, handler):
        if self.busy:
            return 409, {"error": "direct run already active"}
        self.busy = True
        try:
            command = json.loads(handler.body_json() or "{}")
            summary = direct.run_direct(self.store, command, handler.peer_closed)
            return 200, summary
        except direct.InvalidCommand as err:
            return 400, {"error": str(err)}
        finally:
            self.busy = False


class _Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"  # keep-alive: the audit reuses connections
    routes_ref = None

    def body_json(self):
        length = _int(self.headers.get("Content-Length"), 0)
        return self.rfile.read(length).decode() if length > 0 else ""

    def peer_closed(self):
        """The control connection gone away: the engine cancelled the request."""
        try:
            ready, _, _ = select.select([self.connection], [], [], 0)
            if not ready:
                return False
            return self.connection.recv(1, socket.MSG_PEEK | socket.MSG_DONTWAIT) == b""
        except OSError:
            return True

    def _send(self, status, obj):
        body = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def _dispatch(self, table):
        method = getattr(self.routes_ref, table.get(urlparse(self.path).path, "missing"), None)
        if method is None:
            body = b"not found"
            self.send_response(404)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        try:
            self._send(*method(self))
        except Exception as err:  # store failures surface as 500 with the reason
            self._send(500, {"error": str(err)})

    def do_GET(self):
        self._dispatch({"/orm/single": "single", "/orm/multiple": "multiple",
                        "/orm/complex": "complex", "/orm/relations": "relations"})

    def do_POST(self):
        self._dispatch({"/orm/insert": "insert", "/orm/bulk-insert": "bulk_insert",
                        "/_bench/run": "run_direct"})

    def do_PUT(self):
        self._dispatch({"/orm/update": "update"})

    def do_DELETE(self):
        self._dispatch({"/orm/delete": "remove"})

    def log_message(self, fmt, *args):
        pass  # keep the request log quiet: the audit hammers these routes


def run(create):
    """Entry point of the platform: builds the store and serves the fixed route set."""
    pool = _int(os.environ.get("DB_POOL_SIZE"), 0) or 10
    store = create({"url": os.environ.get("DATABASE_URL", ""), "poolSize": pool})
    if isinstance(store, dict):  # the contract allows a mapping of the methods
        store = types.SimpleNamespace(**store)
    routes = _Routes(store)

    class Handler(_Handler):
        routes_ref = routes

    port = _int(os.environ.get("PORT"), 0) or 8080
    server = ThreadingHTTPServer(("0.0.0.0", port), Handler)
    server.serve_forever()
