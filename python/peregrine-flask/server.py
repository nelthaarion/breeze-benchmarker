from flask import Flask, request, Response

TEXT = b"Hello, World!"
CACHE = {"abcdefgh": b"abcdefgh"}
app = Flask(__name__)

@app.route("/")
def index():
    return ""

@app.route("/user/<int:id>", methods=["GET"])
def user_info(id):
    return str(id)

@app.route("/user", methods=["POST"])
def user():
    return ""

@app.get("/bench/plaintext")
def plaintext():
    return Response(TEXT, mimetype="text/plain")

@app.post("/bench/json")
def json_echo():
    return Response(request.get_data(), mimetype="application/json")

@app.get("/bench/query")
def query():
    return request.args.get("seed", "")

@app.get("/bench/path/<id>")
def path_param(id):
    return id

@app.get("/bench/cached/plaintext")
def cached_plaintext():
    return Response(TEXT, mimetype="text/plain")

@app.get("/bench/cached/query")
def cached_query():
    return Response(CACHE.get(request.args.get("key", ""), b""), mimetype="text/plain")
