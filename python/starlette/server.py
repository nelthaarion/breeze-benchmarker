from starlette.applications import Starlette
from starlette.responses import PlainTextResponse, Response
from starlette.routing import Route
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
async def homepage(request): return PlainTextResponse("")
async def user(request): return PlainTextResponse(request.path_params["user_id"])
async def userinfo(request): return PlainTextResponse("")
async def plaintext(request): return Response(CACHED_TEXT,media_type="text/plain")
async def json_echo(request): return Response(await request.body(),media_type="application/json")
async def query(request): return PlainTextResponse(request.query_params.get("seed",""))
async def path_param(request): return PlainTextResponse(request.path_params["id"])
async def cached_plaintext(request): return Response(CACHED_TEXT,media_type="text/plain")
async def cached_query(request):
 value=CACHED_QUERIES.get(request.query_params.get("key",""))
 return Response(value,media_type="text/plain") if value is not None else Response(status_code=404)
app=Starlette(routes=[
 Route("/",homepage),Route("/user/{user_id}",user),Route("/user",userinfo,methods=["POST"]),
 Route("/bench/plaintext",plaintext),Route("/bench/json",json_echo,methods=["POST"]),
 Route("/bench/query",query),Route("/bench/path/{id}",path_param),
 Route("/bench/cached/plaintext",cached_plaintext),Route("/bench/cached/query",cached_query)
])
