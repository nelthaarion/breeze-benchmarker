from veloce import PlainTextResponse, Veloce
from starlette.requests import Request
from starlette.responses import Response

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}
app = Veloce()

@app.get("/")
async def index():
    return PlainTextResponse(content="")

@app.get("/user/{id}")
async def get_user(id: int):
    return PlainTextResponse(content=str(id))

@app.post("/user")
async def create_user():
    return PlainTextResponse(content="")

@app.get("/bench/plaintext")
async def plaintext():
    return Response(content=TEXT, media_type="text/plain")

@app.post("/bench/json")
async def json_echo(request: Request):
    return Response(content=await request.body(), media_type="application/json")

@app.get("/bench/query")
async def query(request: Request):
    return PlainTextResponse(content=request.query_params.get("seed", ""))

@app.get("/bench/path/{id}")
async def path_param(id: str):
    return PlainTextResponse(content=id)

@app.get("/bench/cached/plaintext")
async def cached_plaintext():
    return Response(content=TEXT, media_type="text/plain")

@app.get("/bench/cached/query")
async def cached_query(request: Request):
    return Response(content=CACHE.get(request.query_params.get("key", ""), b""), media_type="text/plain")
