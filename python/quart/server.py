from quart import Quart,request,Response,abort
app=Quart(__name__)
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@app.route("/")
async def index(): return ""
@app.route("/user/<id>")
async def user_info(id): return id
@app.route("/user",methods=["POST"])
async def user(): return ""
@app.get("/bench/plaintext")
async def plaintext(): return Response(CACHED_TEXT,mimetype="text/plain")
@app.post("/bench/json")
async def json_echo(): return Response(await request.get_data(),mimetype="application/json")
@app.get("/bench/query")
async def query(): return request.args.get("seed","")
@app.get("/bench/path/<id>")
async def path_param(id): return id
@app.get("/bench/cached/plaintext")
async def cached_plaintext(): return Response(CACHED_TEXT,mimetype="text/plain")
@app.get("/bench/cached/query")
async def cached_query():
 value=CACHED_QUERIES.get(request.args.get("key",""))
 return Response(value,mimetype="text/plain") if value is not None else abort(404)
