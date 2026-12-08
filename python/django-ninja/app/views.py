from django.http import HttpResponse
from ninja import NinjaAPI
api = NinjaAPI()
CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}
@api.get("")
def index(request): return HttpResponse(status=200)
@api.get("user/{id}")
async def get_user(request, id: str): return HttpResponse(id)
@api.post("user")
async def create_user(request): return HttpResponse(status=200)
@api.get("bench/plaintext")
def plaintext(request): return HttpResponse(CACHED_TEXT, content_type="text/plain")
@api.post("bench/json")
def json_echo(request): return HttpResponse(request.body, content_type="application/json")
@api.get("bench/query")
def query(request): return HttpResponse(request.GET.get("seed", ""))
@api.get("bench/path/{id}")
def path_param(request, id: str): return HttpResponse(id)
@api.get("bench/cached/plaintext")
def cached_plaintext(request): return HttpResponse(CACHED_TEXT, content_type="text/plain")
@api.get("bench/cached/query")
def cached_query(request):
    value = CACHED_QUERIES.get(request.GET.get("key", ""))
    return HttpResponse(value, content_type="text/plain") if value is not None else HttpResponse(status=404)
