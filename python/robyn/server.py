from robyn import Robyn,Request
app=Robyn(__file__)
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}
@app.get("/")
async def index(request): return ""
@app.get("/user/:id")
async def user_info(request): return request.path_params.get("id","")
@app.post("/user")
async def user(request): return ""
@app.get("/bench/plaintext")
async def plaintext(request): return CACHED_TEXT
@app.post("/bench/json")
async def json_echo(request): return request.body
@app.get("/bench/query")
async def query(request): return request.query_params.get("seed","")
@app.get("/bench/path/:id")
async def path_param(request): return request.path_params.get("id","")
@app.get("/bench/cached/plaintext")
async def cached_plaintext(request): return CACHED_TEXT
@app.get("/bench/cached/query")
async def cached_query(request):
 value=CACHED_QUERIES.get(request.query_params.get("key",""))
 return value if value is not None else ""
app.start(host="0.0.0.0",port=3000)
