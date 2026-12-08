import multiprocessing
from sanic import Sanic
from sanic.response import text, raw
app=Sanic("benchmark")
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@app.get("/")
async def index(request): return text("")
@app.get("/user/<id:int>")
async def user_info(request,id): return text(str(id))
@app.post("/user")
async def user(request): return text("")
@app.get("/bench/plaintext")
async def plaintext(request): return raw(CACHED_TEXT)
@app.post("/bench/json")
async def json_echo(request): return raw(request.body,content_type="application/json")
@app.get("/bench/query")
async def query(request): return text(request.args.get("seed",""))
@app.get("/bench/path/<id>")
async def path_param(request,id): return text(id)
@app.get("/bench/cached/plaintext")
async def cached_plaintext(request): return raw(CACHED_TEXT)
@app.get("/bench/cached/query")
async def cached_query(request):
 value=CACHED_QUERIES.get(request.args.get("key",""))
 return raw(value) if value is not None else text("",status=404)
if __name__=="__main__":
 app.run(host="0.0.0.0",port=3000,workers=multiprocessing.cpu_count(),debug=False,access_log=False)
