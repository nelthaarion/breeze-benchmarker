from urllib.parse import parse_qs
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
def app(environ,start_response):
 path=environ["PATH_INFO"]; method=environ["REQUEST_METHOD"]; query=parse_qs(environ.get("QUERY_STRING",""))
 status="200 OK"; headers=[]; body=b""
 if method=="GET" and path in ("/","/bench/plaintext","/bench/cached/plaintext"): body=b"" if path=="/" else CACHED_TEXT
 elif method=="POST" and path=="/bench/json":
  body=environ["wsgi.input"].read(int(environ.get("CONTENT_LENGTH") or 0)); headers=[("Content-Type","application/json")]
 elif method=="GET" and path=="/bench/query": body=query.get("seed",[""])[0].encode()
 elif method=="GET" and path.startswith("/bench/path/"): body=path.rsplit("/",1)[-1].encode()
 elif method=="GET" and path=="/bench/cached/query":
  body=CACHED_QUERIES.get(query.get("key",[""])[0],b"")
  if not body: status="404 Not Found"
 elif method=="GET" and path.startswith("/user/"): body=path[6:].encode()
 elif method=="POST" and path=="/user": body=b""
 else: status="404 Not Found"
 start_response(status,headers); return [body]
