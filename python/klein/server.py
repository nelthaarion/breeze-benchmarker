from klein import Klein

TEXT = b"Hello, World!"
CACHE = {b"abcdefgh": b"abcdefgh"}

app = Klein()

@app.route("/")
def index(request):
    return ""

@app.route("/user/<int:id>", methods=["GET"])
def user_info(request, id):
    return str(id)

@app.route("/user", methods=["POST"])
def user(request):
    return ""

@app.route("/bench/plaintext", methods=["GET"])
def plaintext(request):
    return TEXT

@app.route("/bench/json", methods=["POST"])
def json_echo(request):
    request.setHeader(b"content-type", b"application/json")
    return request.content.read()

@app.route("/bench/query", methods=["GET"])
def query(request):
    return request.args.get(b"seed", [b""])[0]

@app.route("/bench/path/<id>", methods=["GET"])
def path_param(request, id):
    return id

@app.route("/bench/cached/plaintext", methods=["GET"])
def cached_plaintext(request):
    return TEXT

@app.route("/bench/cached/query", methods=["GET"])
def cached_query(request):
    return CACHE.get(request.args.get(b"key", [b""])[0], b"")

application = app.resource
