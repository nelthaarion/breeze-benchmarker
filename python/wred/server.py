from wred import App
from urllib.parse import parse_qs
app=App()
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@app.route("/")
async def index(request): return b"",[("content-type","text/plain")],200
@app.route("/user/{id}")
async def get_user(request,id): return id.encode(),[("content-type","text/plain")],200
@app.route("/user",methods=["POST"])
async def create_user(request): return b"",[("content-type","text/plain")],200
@app.route("/bench/plaintext")
async def plaintext(request): return CACHED_TEXT,[("content-type","text/plain")],200
@app.route("/bench/json",methods=["POST"])
async def json_echo(request):
 body=await request.body()
 return body,[("content-type","application/json")],200
@app.route("/bench/query")
async def query(request): return request.query_params.get("seed","").encode(),[("content-type","text/plain")],200
@app.route("/bench/path/{id}")
async def path_param(request,id): return id.encode(),[("content-type","text/plain")],200
@app.route("/bench/cached/plaintext")
async def cached_plaintext(request): return CACHED_TEXT,[("content-type","text/plain")],200
@app.route("/bench/cached/query")
async def cached_query(request):
 value=CACHED_QUERIES.get(request.query_params.get("key",""))
 return (value,[("content-type","text/plain")],200) if value is not None else (b"",[],404)
