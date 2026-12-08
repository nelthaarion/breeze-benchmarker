from pyramid.config import Configurator
from pyramid.response import Response
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
def empty(request): return Response()
def show(request): return Response(request.matchdict["id"])
def plaintext(request): return Response(CACHED_TEXT,content_type="text/plain")
def json_echo(request): return Response(request.body,content_type="application/json")
def query(request): return Response(request.params.get("seed",""))
def cached_query(request):
 value=CACHED_QUERIES.get(request.params.get("key",""))
 return Response(value,content_type="text/plain") if value is not None else Response(status=404)
with Configurator() as config:
 config.add_route("index","/")
 config.add_route("create_user","/user",request_method="POST")
 config.add_route("get_user","/user/{id}")
 config.add_view(empty,route_name="index")
 config.add_view(empty,route_name="create_user")
 config.add_view(show,route_name="get_user")
 config.add_route("bench_plain","/bench/plaintext"); config.add_view(plaintext,route_name="bench_plain")
 config.add_route("bench_json","/bench/json",request_method="POST"); config.add_view(json_echo,route_name="bench_json")
 config.add_route("bench_query","/bench/query"); config.add_view(query,route_name="bench_query")
 config.add_route("bench_path","/bench/path/{id}"); config.add_view(show,route_name="bench_path")
 config.add_route("bench_cached_plain","/bench/cached/plaintext"); config.add_view(plaintext,route_name="bench_cached_plain")
 config.add_route("bench_cached_query","/bench/cached/query"); config.add_view(cached_query,route_name="bench_cached_query")
 app=config.make_wsgi_app()
