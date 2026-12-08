from urllib.parse import parse_qs
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
async def app(scope,receive,send):
 if scope["type"]!="http": return
 path=scope["path"]; method=scope["method"]; query=parse_qs(scope.get("query_string",b"").decode())
 status=200; headers=[]; body=b""
 if method=="GET" and path in ("/","/bench/plaintext","/bench/cached/plaintext"): body=b"" if path=="/" else CACHED_TEXT
 elif method=="POST" and path=="/bench/json":
  chunks=[]; more=True
  while more:
   event=await receive()
   if event["type"]=="http.request":
    chunks.append(event.get("body",b"")); more=event.get("more_body",False)
  body=b"".join(chunks); headers=[(b"content-type",b"application/json")]
 elif method=="GET" and path=="/bench/query": body=query.get("seed",[""])[0].encode()
 elif method=="GET" and path.startswith("/bench/path/"): body=path.rsplit("/",1)[-1].encode()
 elif method=="GET" and path=="/bench/cached/query":
  body=CACHED_QUERIES.get(query.get("key",[""])[0],b"")
  if not body: status=404
 elif method=="GET" and path.startswith("/user/"): body=path[6:].encode()
 elif method=="POST" and path=="/user": body=b""
 else: status=404
 await send({"type":"http.response.start","status":status,"headers":headers})
 await send({"type":"http.response.body","body":body})
