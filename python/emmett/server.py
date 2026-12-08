from emmett import App, request, response
app=App(__name__)
app.config.handle_static=False
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@app.route("/",output="bytes")
async def index(): return b""
@app.route("/user/<any:id>",output="str")
async def user_info(id): return id
@app.route("/user",methods="post",output="bytes")
async def user(): return b""
@app.route("/bench/plaintext",output="bytes")
async def plaintext(): return CACHED_TEXT
@app.route("/bench/json",methods="post",output="bytes")
async def json_echo():
 response.headers["Content-Type"]="application/json"
 return await request.body
@app.route("/bench/query",output="str")
async def query(): return request.query_params.get("seed","")
@app.route("/bench/path/<any:id>",output="str")
async def path_param(id): return id
@app.route("/bench/cached/plaintext",output="bytes")
async def cached_plaintext(): return CACHED_TEXT
@app.route("/bench/cached/query",output="bytes")
async def cached_query():
 value=CACHED_QUERIES.get(request.query_params.get("key",""))
 if value is None:
  response.status=404
  return b""
 return value
