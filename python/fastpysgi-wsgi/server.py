import fastpysgi
from urllib.parse import parse_qs
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
def app(env,start_response):
 path=env["PATH_INFO"]; method=env.get("REQUEST_METHOD","GET"); query=parse_qs(env.get("QUERY_STRING",""))
 status="200 OK"; headers=[]; body=b""
 if method=="GET" and path in ("/","/bench/plaintext","/bench/cached/plaintext"): body=b"" if path=="/" else CACHED_TEXT
 elif method=="POST" and path=="/bench/json":
  length=int(env.get("CONTENT_LENGTH") or 0); body=env["wsgi.input"].read(length); headers=[("Content-Type","application/json")]
 elif method=="GET" and path=="/bench/query": body=query.get("seed",[""])[0].encode()
 elif method=="GET" and path.startswith("/bench/path/"): body=path.rsplit("/",1)[-1].encode()
 elif method=="GET" and path=="/bench/cached/query":
  body=CACHED_QUERIES.get(query.get("key",[""])[0],b"")
  if not body: status="404 Not Found"
 elif method=="GET" and path.startswith("/user/"): body=path[6:].encode()
 elif method=="POST" and path=="/user": body=b""
 else: status="404 Not Found"
 start_response(status,headers); return [body]
if __name__=="__main__":
 import optparse,multiprocessing
 parser=optparse.OptionParser("usage: %prog [options]",add_help_option=False)
 parser.add_option("-h","--host",dest="host",default="0.0.0.0",type="string")
 parser.add_option("-p","--port",dest="port",default=3000,type="int")
 parser.add_option("-w","--workers",dest="workers",default=0,type="int")
 opt,_=parser.parse_args()
 fastpysgi.run(app,opt.host,opt.port,workers=opt.workers or multiprocessing.cpu_count())
