"""Django implementation of the eight benchmark routes.

One file: settings, views and the URLconf are configured inline, and the module exposes
`application`, the WSGI entry point the platform's launcher serves (one sync worker
per CPU, exactly like every other language's launcher).
"""
import json

import django
from django.conf import settings
from django.core.wsgi import get_wsgi_application
from django.http import HttpRequest, HttpResponse, JsonResponse
from django.urls import path

settings.configure(
    DEBUG=False,
    ALLOWED_HOSTS=["*"],
    ROOT_URLCONF=__name__,
    DATABASES={},  # the framework suite has no database
    DEFAULT_AUTO_FIELD="django.db.models.AutoField",
    USE_TZ=True,
)
django.setup()


def _int(value, default=0):
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


# --- views -----------------------------------------------------------------------------

def plaintext(request: HttpRequest) -> HttpResponse:
    return HttpResponse("Hello, World!", content_type="text/plain; charset=utf-8")


def json_route(request: HttpRequest) -> HttpResponse:
    """GET /json serialises the fixed message; POST /json computes the body's name/count/sum."""
    if request.method == "POST":
        try:
            body = json.loads(request.body)
        except (ValueError, UnicodeDecodeError):
            return HttpResponse("invalid JSON body", status=400, content_type="text/plain")
        values = body.get("values", [])
        if not isinstance(body.get("name", ""), str) or not isinstance(values, list):
            return HttpResponse("invalid JSON body", status=400, content_type="text/plain")
        return JsonResponse({"name": body.get("name", ""), "count": len(values),
                             "sum": sum(v for v in values if isinstance(v, (int, float)))})
    return JsonResponse({"message": "Hello, World!"})


def query(request: HttpRequest) -> JsonResponse:
    return JsonResponse({"name": request.GET.get("name", ""), "age": _int(request.GET.get("age"))})


def route(request: HttpRequest, id: int) -> JsonResponse:
    return JsonResponse({"id": id})


def headers(request: HttpRequest) -> JsonResponse:
    response = JsonResponse({"id": request.headers.get("X-Bench-Id", ""),
                             "name": request.headers.get("X-Bench-Name", "")})
    response["X-Echo-Id"] = request.headers.get("X-Bench-Id", "")
    return response


# --- cached routes --------------------------------------------------------------------

# The complete plaintext payload, prepared before the server starts accepting requests
# (a module constant); the /cached-plaintext handler only replays it.
CACHED_PLAINTEXT = "Hello, World!"

# A bounded cache of complete serialized JSON responses. The key covers every input the
# /cached-query response depends on: the exact name and the parsed age, the same two
# parameters /query reads. One dict per worker process (the platform runs one worker per CPU),
# so no lock is needed; one arbitrary entry is evicted when the capacity is reached, which
# bounds memory; the benchmark's ~256-key working set never reaches it.
QUERY_CACHE = {}
QUERY_CACHE_CAP = 8192


def cached_plaintext(request: HttpRequest) -> HttpResponse:
    return HttpResponse(CACHED_PLAINTEXT, content_type="text/plain; charset=utf-8")


def cached_query(request: HttpRequest) -> HttpResponse:
    name = request.GET.get("name", "")
    age = _int(request.GET.get("age"))
    key = (name, age)
    body = QUERY_CACHE.get(key)
    if body is None:
        # Miss: build the response exactly like /query does (same fields, same values),
        # keep the complete serialized body and replay it verbatim on the next hit.
        body = json.dumps({"name": name, "age": age}, separators=(",", ":"))
        if len(QUERY_CACHE) >= QUERY_CACHE_CAP:
            QUERY_CACHE.pop(next(iter(QUERY_CACHE)))  # bound the cache: drop one entry
        QUERY_CACHE[key] = body
    return HttpResponse(body, content_type="application/json")


urlpatterns = [
    path("plaintext", plaintext),
    path("json", json_route),
    path("query", query),
    path("route/<int:id>", route),
    path("headers", headers),
    path("cached-plaintext", cached_plaintext),
    path("cached-query", cached_query),
]
# The contract's routes carry no trailing slash, so Django's APPEND_SLASH redirect must be off.
settings.APPEND_SLASH = False

application = get_wsgi_application()
