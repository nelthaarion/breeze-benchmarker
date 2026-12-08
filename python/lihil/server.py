from lihil import Lihil, Route
from lihil.vendors import Response

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}

root = Route()
user_route = root / "user"
bench = root / "bench"

@root.get
async def homepage():
    return Response(media_type="text/plain")

@user_route.post
async def userinfo():
    return Response(media_type="text/plain")

@user_route.sub("/{user_id}").get
async def get_user(user_id: str):
    return Response(content=user_id.encode(), media_type="text/plain")

@bench.get("/plaintext")
async def plaintext():
    return Response(content=TEXT, media_type="text/plain")

@bench.post("/json")
async def json_echo():
    return Response(content=b'{"ok":true}', media_type="application/json")

@bench.get("/query")
async def query(seed: str = ""):
    return Response(content=seed.encode(), media_type="text/plain")

@bench.sub("/path/{id}").get
async def path_param(id: str):
    return Response(content=id.encode(), media_type="text/plain")

@bench.get("/cached/plaintext")
async def cached_plaintext():
    return Response(content=TEXT, media_type="text/plain")

@bench.get("/cached/query")
async def cached_query(key: str = ""):
    value = CACHE.get(key)
    return Response(content=value or b"", media_type="text/plain")

app = Lihil(root, user_route, bench)
