from fastapi import FastAPI, Request
from starlette.responses import PlainTextResponse, Response

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}
app = FastAPI()

@app.get("/")
async def index():
    return PlainTextResponse("")

@app.get("/user/{id}")
async def get_user(id: int):
    return PlainTextResponse(str(id))

@app.post("/user")
async def create_user():
    return PlainTextResponse("")

@app.get("/bench/plaintext")
async def plaintext():
    return Response(TEXT, media_type="text/plain")

@app.post("/bench/json")
async def json_echo(request: Request):
    return Response(await request.body(), media_type="application/json")

@app.get("/bench/query")
async def query(request: Request):
    return PlainTextResponse(request.query_params.get("seed", ""))

@app.get("/bench/path/{id}")
async def path_param(id: str):
    return PlainTextResponse(id)

@app.get("/bench/cached/plaintext")
async def cached_plaintext():
    return Response(TEXT, media_type="text/plain")

@app.get("/bench/cached/query")
async def cached_query(request: Request):
    value = CACHE.get(request.query_params.get("key", ""))
    return Response(value or b"", media_type="text/plain")
