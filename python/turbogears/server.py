from tg import MinimalApplicationConfigurator, RestController, TGController, expose
from webob import Request, Response
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
class BenchController(TGController):
 @expose()
 def plaintext(self): return Response(body=CACHED_TEXT,content_type="text/plain")
 @expose()
 def json(self): return Response(body=Request.blank("/").body,content_type="application/json")
 @expose()
 def query(self,seed=""): return seed
 @expose()
 def path(self,id): return id
 @expose()
 def cached_plaintext(self): return Response(body=CACHED_TEXT,content_type="text/plain")
 @expose()
 def cached_query(self,key=""): return Response(body=CACHED_QUERIES.get(key,b""),content_type="text/plain")
class UserController(RestController):
 @expose()
 def post(self): return ""
 @expose()
 def get_one(self,id): return id
class RootController(TGController):
 user=UserController()
 bench=BenchController()
 @expose()
 def index(self): return ""
config=MinimalApplicationConfigurator()
config.update_blueprint({"root_controller":RootController()})
app=config.make_wsgi_app()
