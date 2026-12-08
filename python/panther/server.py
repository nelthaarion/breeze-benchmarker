from panther import Panther
from panther.app import API
from panther.request import Request
from panther.response import PlainTextResponse, Response

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

@API(methods=["GET"])
async def index():
    return PlainTextResponse("")

@API(methods=["GET"])
async def get_user(id: str):
    return PlainTextResponse(id)

@API(methods=["POST"])
async def create_user():
    return PlainTextResponse("")

@API(methods=["GET"])
async def plaintext():
    return PlainTextResponse(TEXT)

@API(methods=["POST"])
async def json_echo(request: Request):
    return Response(data=request.data)

@API(methods=["GET"])
async def query(request: Request):
    return PlainTextResponse(request.query_params.get("seed", ""))

@API(methods=["GET"])
async def path_param(id: str):
    return PlainTextResponse(id)

@API(methods=["GET"])
async def cached_plaintext():
    return PlainTextResponse(TEXT)

@API(methods=["GET"])
async def cached_query(request: Request):
    return PlainTextResponse(CACHE.get(request.query_params.get("key", ""), ""))

urls = {
    "/": index,
    "/user/<id>/": get_user,
    "/user/": create_user,
    "/bench/plaintext/": plaintext,
    "/bench/json/": json_echo,
    "/bench/query/": query,
    "/bench/path/<id>/": path_param,
    "/bench/cached/plaintext/": cached_plaintext,
    "/bench/cached/query/": cached_query,
}
app = Panther(__name__, configs=__name__, urls=urls)
