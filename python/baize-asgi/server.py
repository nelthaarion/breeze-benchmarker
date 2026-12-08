from baize.asgi import request_response, Router, PlainTextResponse, Response

CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}

@request_response
async def homepage(request):
    return PlainTextResponse("")

@request_response
async def user(request):
    return PlainTextResponse(request.path_params["user_id"])

@request_response
async def userinfo(request):
    return PlainTextResponse("")

@request_response
async def plaintext(request):
    return PlainTextResponse(CACHED_TEXT)

@request_response
async def json_echo(request):
    return PlainTextResponse(await request.body, media_type="application/json")

@request_response
async def query(request):
    return PlainTextResponse(request.query_params.get("seed", ""))

@request_response
async def path_param(request):
    return PlainTextResponse(request.path_params["id"])

@request_response
async def cached_plaintext(request):
    return PlainTextResponse(CACHED_TEXT)

@request_response
async def cached_query(request):
    value = CACHED_QUERIES.get(request.query_params.get("key", ""))
    return PlainTextResponse(value) if value is not None else Response(status_code=404)

app = Router(
    ("/", homepage),
    ("/user/{user_id}", user),
    ("/user", userinfo),
    ("/bench/plaintext", plaintext),
    ("/bench/json", json_echo),
    ("/bench/query", query),
    ("/bench/path/{id}", path_param),
    ("/bench/cached/plaintext", cached_plaintext),
    ("/bench/cached/query", cached_query),
)
