from blacksheep.server import Application
from blacksheep.server.responses import text, Response
from blacksheep import Request

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

app = Application()

@app.router.get("/")
async def home(_) -> Response:
    return text("")

@app.router.get("/user/{id}")
async def user_info(_, id: int) -> Response:
    return text(f"{id}")

@app.router.post("/user")
async def user(_) -> Response:
    return text("")

@app.router.get("/bench/plaintext")
async def plaintext(_) -> Response:
    return text(TEXT)

@app.router.post("/bench/json")
async def json_echo(request: Request) -> Response:
    return Response(200, content=await request.read(), content_type="application/json")

@app.router.get("/bench/query")
async def query(request: Request) -> Response:
    return text(request.query.get("seed", b"").decode())

@app.router.get("/bench/path/{id}")
async def path_param(_, id: str) -> Response:
    return text(id)

@app.router.get("/bench/cached/plaintext")
async def cached_plaintext(_) -> Response:
    return text(TEXT)

@app.router.get("/bench/cached/query")
async def cached_query(request: Request) -> Response:
    return text(CACHE.get(request.query.get("key", b"").decode(), ""))
