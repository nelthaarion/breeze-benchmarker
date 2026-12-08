from django.http import HttpResponse
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
def index(request): return HttpResponse(status=200)
def get_user(request,id): return HttpResponse(id)
def create_user(request): return HttpResponse(status=200)
def plaintext(request): return HttpResponse(CACHED_TEXT,content_type="text/plain")
def json_echo(request): return HttpResponse(request.body,content_type="application/json")
def query(request): return HttpResponse(request.GET.get("seed",""))
def path_param(request,id): return HttpResponse(id)
def cached_plaintext(request): return HttpResponse(CACHED_TEXT,content_type="text/plain")
def cached_query(request):
 value=CACHED_QUERIES.get(request.GET.get("key",""))
 return HttpResponse(value,content_type="text/plain") if value is not None else HttpResponse(status=404)
