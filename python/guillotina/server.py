from guillotina import configure
from guillotina.factory import make_app
from guillotina.interfaces import IApplication
from guillotina.response import Response

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}

def text(body=TEXT, content_type="text/plain"):
    return Response(body=body, headers={"Content-Type": content_type})

@configure.service(method="GET", context=IApplication, permission="guillotina.Public")
async def index(context, request):
    return Response(body=b"")

@configure.service(method="GET", context=IApplication, permission="guillotina.Public", name="/user/{id}")
async def user_info(context, request):
    return Response(body=request.matchdict["id"].encode())

@configure.service(method="POST", context=IApplication, permission="guillotina.Public", name="/user")
async def user_info_post(context, request):
    return Response(body=b"")

@configure.service(method="GET", context=IApplication, permission="guillotina.Public", name="/bench/plaintext")
async def plaintext(context, request):
    return text()

@configure.service(method="POST", context=IApplication, permission="guillotina.Public", name="/bench/json")
async def json_echo(context, request):
    return text(await request.read(), "application/json")

@configure.service(method="GET", context=IApplication, permission="guillotina.Public", name="/bench/query")
async def query(context, request):
    return text(request.query.get("seed", "").encode())

@configure.service(method="GET", context=IApplication, permission="guillotina.Public", name="/bench/path/{id}")
async def path_param(context, request):
    return text(request.matchdict["id"].encode())

@configure.service(method="GET", context=IApplication, permission="guillotina.Public", name="/bench/cached/plaintext")
async def cached_plaintext(context, request):
    return text()

@configure.service(method="GET", context=IApplication, permission="guillotina.Public", name="/bench/cached/query")
async def cached_query(context, request):
    value = CACHE.get(request.query.get("key", ""))
    return text(value) if value is not None else Response(status=404)

app = make_app(settings={"applications": ["server"]})
