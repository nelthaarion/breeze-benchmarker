from django.http import HttpResponse

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}

def index(request):
    return HttpResponse(status=200)

def get_user(request, id):
    return HttpResponse(id)

def create_user(request):
    return HttpResponse(status=200)

def plaintext(request):
    return HttpResponse(TEXT, content_type="text/plain")

def json_echo(request):
    return HttpResponse(request.body, content_type="application/json")

def query(request):
    return HttpResponse(request.GET.get("seed", ""))

def path_param(request, id):
    return HttpResponse(id)

def cached_plaintext(request):
    return HttpResponse(TEXT, content_type="text/plain")

def cached_query(request):
    return HttpResponse(CACHE.get(request.GET.get("key", ""), b""), content_type="text/plain")
