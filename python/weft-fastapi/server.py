from fastapi import FastAPI,Request
from starlette.responses import PlainTextResponse,Response
app=FastAPI()
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@app.get("/")
async def index(): return PlainTextResponse("")
@app.get("/user/{id}")
async def get_user(id:int): return PlainTextResponse(str(id))
@app.post("/user")
async def create_user(): return PlainTextResponse("")
@app.get("/bench/plaintext")
async def plaintext(): return Response(CACHED_TEXT,media_type="text/plain")
@app.post("/bench/json")
async def json_echo(request:Request): return Response(await request.body(),media_type="application/json")
@app.get("/bench/query")
async def query(request:Request): return PlainTextResponse(request.query_params.get("seed",""))
@app.get("/bench/path/{id}")
async def path_param(id:str): return PlainTextResponse(id)
@app.get("/bench/cached/plaintext")
async def cached_plaintext(): return Response(CACHED_TEXT,media_type="text/plain")
@app.get("/bench/cached/query")
async def cached_query(request:Request):
 value=CACHED_QUERIES.get(request.query_params.get("key",""))
 return Response(value,media_type="text/plain") if value is not None else Response(status_code=404)
