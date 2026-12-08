from urllib.parse import parse_qs, urlsplit
from heaven import Router

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

async def empty_text_response(req, res, ctx):
    res.body = ""

async def get_user_by_id(req, res, ctx):
    res.body = f"{req.params.get('id')}"

async def get_plaintext(req, res, ctx):
    res.body = TEXT

async def json_echo(req, res, ctx):
    body = req.body
    if callable(body):
        body = body()
        if hasattr(body, "__await__"):
            body = await body
    res.body = body
    res.headers["content-type"] = "application/json"

async def query(req, res, ctx):
    raw = getattr(req, "url", "")
    if not isinstance(raw, str):
        raw = str(raw)
    res.body = parse_qs(urlsplit(raw).query).get("seed", [""])[0]

async def path_param(req, res, ctx):
    res.body = f"{req.params.get('id')}"

async def cached_query(req, res, ctx):
    raw = getattr(req, "url", "")
    if not isinstance(raw, str):
        raw = str(raw)
    value = CACHE.get(parse_qs(urlsplit(raw).query).get("key", [""])[0])
    res.body = value if value is not None else ""
    if value is None:
        res.status = 404

app = Router()
app.GET("/", empty_text_response)
app.GET("/user/:id", get_user_by_id)
app.POST("/user", empty_text_response)
app.GET("/bench/plaintext", get_plaintext)
app.POST("/bench/json", json_echo)
app.GET("/bench/query", query)
app.GET("/bench/path/:id", path_param)
app.GET("/bench/cached/plaintext", get_plaintext)
app.GET("/bench/cached/query", cached_query)
