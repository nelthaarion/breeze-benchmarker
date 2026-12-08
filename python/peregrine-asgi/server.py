from urllib.parse import parse_qs

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}

async def app(scope, receive, send):
    if scope["type"] != "http":
        return

    path, method = scope["path"], scope["method"]
    query = parse_qs(scope.get("query_string", b"").decode())
    body = b""
    if method == "POST":
        while True:
            event = await receive()
            if event["type"] == "http.request":
                body += event.get("body", b"")
                if not event.get("more_body", False):
                    break
            elif event["type"] == "http.disconnect":
                break

    status, headers, payload = 200, [], b""
    if method == "GET" and path == "/":
        pass
    elif method == "GET" and path.startswith("/user/"):
        payload = path[6:].encode()
    elif method == "POST" and path == "/user":
        pass
    elif method == "GET" and path == "/bench/plaintext":
        payload, headers = TEXT, [(b"content-type", b"text/plain")]
    elif method == "POST" and path == "/bench/json":
        payload, headers = body, [(b"content-type", b"application/json")]
    elif method == "GET" and path == "/bench/query":
        payload = query.get("seed", [""])[0].encode()
    elif method == "GET" and path.startswith("/bench/path/"):
        payload = path[len("/bench/path/"):].encode()
    elif method == "GET" and path == "/bench/cached/plaintext":
        payload, headers = TEXT, [(b"content-type", b"text/plain")]
    elif method == "GET" and path == "/bench/cached/query":
        payload = CACHE.get(query.get("key", [""])[0], b"")
    else:
        status = 404

    await send({"type": "http.response.start", "status": status, "headers": headers})
    await send({"type": "http.response.body", "body": payload})
