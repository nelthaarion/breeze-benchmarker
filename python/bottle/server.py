from bottle import Bottle, request, response, abort

app = Bottle()
CACHED_TEXT = b"Hello, World!"
CACHED_QUERIES = {"abcdefgh": b"abcdefgh", "ijklmnop": b"ijklmnop", "qrstuvwx": b"qrstuvwx"}

@app.route("/")
def index():
    return ""

@app.route("/user/<id:int>", method="GET")
def user_info(id):
    return str(id)

@app.route("/user", method="POST")
def user():
    return ""

@app.get("/bench/plaintext")
def plaintext():
    response.content_type = "text/plain; charset=utf-8"
    return CACHED_TEXT

@app.post("/bench/json")
def json_echo():
    body = request.body.read()
    response.content_type = "application/json"
    return body

@app.get("/bench/query")
def query():
    return request.query.get("seed", "")

@app.get("/bench/path/<id>")
def path_param(id):
    return id

@app.get("/bench/cached/plaintext")
def cached_plaintext():
    return CACHED_TEXT

@app.get("/bench/cached/query")
def cached_query():
    value = CACHED_QUERIES.get(request.query.get("key", ""))
    if value is None:
        abort(404)
    return value

if __name__ == "__main__":
    import sys
    options = {"host": "0.0.0.0", "port": sys.argv[1]}
    if len(sys.argv) > 2:
        options["server"] = sys.argv[2]
    app.run(**options)
