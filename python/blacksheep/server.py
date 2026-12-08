from blacksheep.server import Application
from blacksheep.server.responses import text, Response

app = Application()
CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}

@app.router.get("/")
async def home(_):
    return text("")

@app.router.get("/user/:id")
async def user_info(_, id: int):
    return text(f"{id}")

@app.router.post("/user")
async def user(_):
    return text("")

@app.router.get("/bench/plaintext")
async def plaintext(_):
    return Response(200, [(b"content-type", b"text/plain; charset=utf-8")], CACHED_TEXT)

@app.router.post("/bench/json")
async def json_echo(request):
    body = await request.read()
    return Response(200, [(b"content-type", b"application/json")], body)

@app.router.get("/bench/query")
async def query(request):
    return text(request.query.get("seed", ""))

@app.router.get("/bench/path/:id")
async def path_param(_, id: str):
    return text(id)

@app.router.get("/bench/cached/plaintext")
async def cached_plaintext(_):
    return Response(200, [(b"content-type", b"text/plain; charset=utf-8")], CACHED_TEXT)

@app.router.get("/bench/cached/query")
async def cached_query(request):
    value = CACHED_QUERIES.get(request.query.get("key", ""))
    return text(value.decode()) if value is not None else Response(404, [], b"")

