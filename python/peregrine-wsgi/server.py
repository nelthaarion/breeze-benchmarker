from urllib.parse import parse_qs

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}

def app(environ, start_response):
    path = environ["PATH_INFO"]
    method = environ["REQUEST_METHOD"]
    query = parse_qs(environ.get("QUERY_STRING", ""))
    if method == "GET" and path == "/":
        status, headers, body = "200 OK", [], b""
    elif method == "GET" and path.startswith("/user/"):
        status, headers, body = "200 OK", [], path[6:].encode()
    elif method == "POST" and path == "/user":
        status, headers, body = "200 OK", [], b""
    elif method == "GET" and path == "/bench/plaintext":
        status, headers, body = "200 OK", [("Content-Type", "text/plain")], TEXT
    elif method == "POST" and path == "/bench/json":
        length = int(environ.get("CONTENT_LENGTH") or 0)
        body = environ["wsgi.input"].read(length)
        status, headers = "200 OK", [("Content-Type", "application/json")]
    elif method == "GET" and path == "/bench/query":
        status, headers, body = "200 OK", [], query.get("seed", [""])[0].encode()
    elif method == "GET" and path.startswith("/bench/path/"):
        status, headers, body = "200 OK", [], path[len("/bench/path/"):].encode()
    elif method == "GET" and path == "/bench/cached/plaintext":
        status, headers, body = "200 OK", [("Content-Type", "text/plain")], TEXT
    elif method == "GET" and path == "/bench/cached/query":
        status, headers, body = "200 OK", [], CACHE.get(query.get("key", [""])[0], b"")
    else:
        status, headers, body = "404 Not Found", [], b""
    start_response(status, headers)
    return [body]
