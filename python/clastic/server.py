from clastic import Application, Route, render_basic
CACHED_TEXT="Hello, World!"
CACHED_QUERIES={"abcdefgh":"abcdefgh","ijklmnop":"ijklmnop","qrstuvwx":"qrstuvwx"}
def index(): return ""
def create_user(): return ""
def get_user(id): return id
def plaintext(): return CACHED_TEXT
def json_echo(request): return request.get_data()
def query(request): return request.args.get("seed","")
def path_param(id): return id
def cached_plaintext(): return CACHED_TEXT
def cached_query(request):
    return CACHED_QUERIES.get(request.args.get("key",""),"")
routes=[
 Route("/",index,render_basic),
 Route("/user",create_user,render_basic,methods=["POST"]),
 Route("/user/<id>",get_user,render_basic),
 Route("/bench/plaintext",plaintext,render_basic),
 Route("/bench/json",json_echo,render_basic,methods=["POST"]),
 Route("/bench/query",query,render_basic),
 Route("/bench/path/<id>",path_param,render_basic),
 Route("/bench/cached/plaintext",cached_plaintext,render_basic),
 Route("/bench/cached/query",cached_query,render_basic),
]
app=Application(routes)
