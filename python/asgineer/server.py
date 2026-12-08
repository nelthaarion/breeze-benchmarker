import asgineer

CACHED_TEXT = "Hello, World!"
CACHED_QUERIES = {"abcdefgh": "abcdefgh", "ijklmnop": "ijklmnop", "qrstuvwx": "qrstuvwx"}

@asgineer.to_asgi
async def app(request):
    path = request.path
    method = request.method
    if method == "GET" and path in ("/", "/bench/plaintext", "/bench/cached/plaintext"):
        return CACHED_TEXT if path != "/" else ""
    if method == "GET" and path == "/bench/query":
        return request.querydict.get("seed", "")
    if method == "GET" and path.startswith("/bench/path/"):
        return path.rsplit("/", 1)[-1]
    if method == "GET" and path == "/bench/cached/query":
        value = CACHED_QUERIES.get(request.querydict.get("key", ""))
        return (200, {}, value) if value is not None else (404, {}, "")
    if method == "POST" and path == "/bench/json":
        body = await request.get_body()
        return 200, {"content-type": "application/json"}, body
    if method == "GET" and path.startswith("/user/"):
        return path.rsplit("/", 1)[-1]
    if method == "POST" and path == "/user":
        return ""
    return 404, {}, ""
