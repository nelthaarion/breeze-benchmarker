from indexpy import Index, request

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}
app = Index()

@app.router.http("/")
async def homepage():
    return ""

@app.router.http("/user/{user_id}")
async def user():
    return request.path_params["user_id"]

@app.router.http("/bench/plaintext")
async def plaintext():
    return TEXT

@app.router.http("/bench/json")
async def json_echo():
    body = request.body
    if callable(body):
        body = body()
        if hasattr(body, "__await__"):
            body = await body
    return body

@app.router.http("/bench/query")
async def query():
    return request.query_params.get("seed", "")

@app.router.http("/bench/path/{id}")
async def path_param():
    return request.path_params["id"]

@app.router.http("/bench/cached/plaintext")
async def cached_plaintext():
    return TEXT

@app.router.http("/bench/cached/query")
async def cached_query():
    return CACHE.get(request.query_params.get("key", ""), "")

@app.router.http("/user")
async def userinfo():
    return ""
