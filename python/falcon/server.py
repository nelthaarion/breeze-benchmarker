import falcon
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
class Empty:
 def on_get(self,req,resp): resp.data=b""
 def on_post(self,req,resp): resp.data=b""
class User:
 def on_get(self,req,resp,id): resp.text=id
class Plain:
 def on_get(self,req,resp): resp.data=CACHED_TEXT
class JSON:
 def on_post(self,req,resp):
  resp.content_type="application/json"
  resp.data=req.stream.read()
class Query:
 def on_get(self,req,resp): resp.text=req.get_param("seed") or ""
class Path:
 def on_get(self,req,resp,id): resp.text=id
class CachedQuery:
 def on_get(self,req,resp):
  value=CACHED_QUERIES.get(req.get_param("key"))
  if value is None: resp.status=falcon.HTTP_404
  else: resp.data=value
app=falcon.App()
app.add_route("/",Empty()); app.add_route("/user",Empty()); app.add_route("/user/{id}",User())
app.add_route("/bench/plaintext",Plain()); app.add_route("/bench/json",JSON())
app.add_route("/bench/query",Query()); app.add_route("/bench/path/{id}",Path())
app.add_route("/bench/cached/plaintext",Plain()); app.add_route("/bench/cached/query",CachedQuery())
