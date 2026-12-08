from litestar import Litestar, MediaType, get, post, Request, Response
CACHED_TEXT=b"Hello, World!"
CACHED_QUERIES={"abcdefgh":b"abcdefgh","ijklmnop":b"ijklmnop","qrstuvwx":b"qrstuvwx"}
@get("/",media_type=MediaType.TEXT)
async def index()->str: return ""
@get("/user/{id:int}",media_type=MediaType.TEXT)
async def get_user(id:int)->str: return str(id)
@post("/user",media_type=MediaType.TEXT)
async def create_user()->str: return ""
@get("/bench/plaintext")
async def plaintext()->Response: return Response(content=CACHED_TEXT,media_type="text/plain")
@post("/bench/json")
async def json_echo(request:Request)->Response: return Response(content=await request.body(),media_type="application/json")
@get("/bench/query")
async def query(request:Request)->str: return request.query_params.get("seed","")
@get("/bench/path/{id:str}")
async def path_param(id:str)->str: return id
@get("/bench/cached/plaintext")
async def cached_plaintext()->Response: return Response(content=CACHED_TEXT,media_type="text/plain")
@get("/bench/cached/query")
async def cached_query(request:Request)->Response:
 value=CACHED_QUERIES.get(request.query_params.get("key",""))
 return Response(content=value,media_type="text/plain") if value is not None else Response(status_code=404)
app=Litestar(route_handlers=[index,get_user,create_user,plaintext,json_echo,query,path_param,cached_plaintext,cached_query],openapi_config=None)
