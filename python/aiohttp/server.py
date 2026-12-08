from aiohttp import web

routes = web.RouteTableDef()
CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}

@routes.get("/")
async def index(request):
    return web.Response(text="")

@routes.post("/user")
async def user_info(request):
    return web.Response(text="")

@routes.get("/user/{id}")
async def user_id(request):
    return web.Response(text=request.match_info["id"])

@routes.get("/bench/plaintext")
async def plaintext(request):
    return web.Response(body=CACHED_TEXT)

@routes.post("/bench/json")
async def json_echo(request):
    return web.Response(body=await request.read(), content_type="application/json")

@routes.get("/bench/query")
async def query(request):
    return web.Response(text=request.query.get("seed", ""))

@routes.get("/bench/path/{id}")
async def path_param(request):
    return web.Response(text=request.match_info["id"])

@routes.get("/bench/cached/plaintext")
async def cached_plaintext(request):
    return web.Response(body=CACHED_TEXT)

@routes.get("/bench/cached/query")
async def cached_query(request):
    value = CACHED_QUERIES.get(request.query.get("key", ""))
    if value is None:
        raise web.HTTPNotFound()
    return web.Response(body=value)

async def app():
    application = web.Application()
    application.add_routes(routes)
    return application

if __name__ == "__main__":
    import sys
    web.run_app(app(), port=int(sys.argv.pop()) or 3000)
