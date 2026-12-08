import responder
app=responder.API()
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@app.route("/")
async def index(req,resp): resp.text=""
@app.route("/user/{id}")
async def user(req,resp,*,id): resp.text=id
@app.route("/user")
async def create(req,resp): resp.text=""
@app.route("/bench/plaintext")
async def plaintext(req,resp): resp.content=CACHED_TEXT; resp.content_type="text/plain"
@app.route("/bench/json",methods=["POST"])
async def json_echo(req,resp): resp.content=await req.content; resp.content_type="application/json"
@app.route("/bench/query")
async def query(req,resp): resp.text=req.params.get("seed","")
@app.route("/bench/path/{id}")
async def path_param(req,resp,*,id): resp.text=id
@app.route("/bench/cached/plaintext")
async def cached_plaintext(req,resp): resp.content=CACHED_TEXT; resp.content_type="text/plain"
@app.route("/bench/cached/query")
async def cached_query(req,resp):
 value=CACHED_QUERIES.get(req.params.get("key",""))
 if value is None: resp.status_code=404
 else: resp.content=value
