import tornado.httpserver,tornado.ioloop,tornado.web
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
class MainHandler(tornado.web.RequestHandler):
 def get(self): self.write("")
class UserHandler(tornado.web.RequestHandler):
 def post(self): self.write("")
class UserInfoHandler(tornado.web.RequestHandler):
 def get(self,id): self.write(id)
class PlainHandler(tornado.web.RequestHandler):
 def get(self): self.set_header("Content-Type","text/plain"); self.write(CACHED_TEXT)
class JSONHandler(tornado.web.RequestHandler):
 def post(self): self.set_header("Content-Type","application/json"); self.write(self.request.body)
class QueryHandler(tornado.web.RequestHandler):
 def get(self): self.write(self.get_query_argument("seed",""))
class CachedQueryHandler(tornado.web.RequestHandler):
 def get(self):
  value=CACHED_QUERIES.get(self.get_query_argument("key",""))
  if value is None: self.set_status(404)
  else: self.write(value)
def main():
 app=tornado.web.Application([
  (r"/",MainHandler),(r"/user",UserHandler),(r"/user/(\d+)",UserInfoHandler),
  (r"/bench/plaintext",PlainHandler),(r"/bench/json",JSONHandler),
  (r"/bench/query",QueryHandler),(r"/bench/path/([^/]+)",UserInfoHandler),
  (r"/bench/cached/plaintext",PlainHandler),(r"/bench/cached/query",CachedQueryHandler)
 ])
 server=tornado.httpserver.HTTPServer(app); server.bind(3000); server.start(0); tornado.ioloop.IOLoop.current().start()
if __name__=="__main__": main()
