from clastic import Application, render_basic

CACHED_TEXT = "Hello, World!"
CACHED_QUERIES = {"abcdefgh": "abcdefgh", "ijklmnop": "ijklmnop", "qrstuvwx": "qrstuvwx"}

def index():
    return ""

def create_user():
    return ""

def get_user(id):
    return id

def plaintext():
    return CACHED_TEXT

def json_echo(request):
    return request.body

def query(seed=""):
    return seed

def path_param(id):
    return id

def cached_plaintext():
    return CACHED_TEXT

def cached_query(key=""):
    return CACHED_QUERIES.get(key, "")

routes = [
    ("/", index, render_basic),
    ("/user", create_user, render_basic),
    ("/user/<id>", get_user, render_basic),
    ("/bench/plaintext", plaintext, render_basic),
    ("/bench/json", json_echo, render_basic, ["POST"]),
    ("/bench/query", query, render_basic),
    ("/bench/path/<id>", path_param, render_basic),
    ("/bench/cached/plaintext", cached_plaintext, render_basic),
    ("/bench/cached/query", cached_query, render_basic),
]
app = Application(routes)
