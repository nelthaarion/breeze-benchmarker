import multiprocessing
from oxapy import Oxapy, Router, get, post

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

@get("/")
def index(_):
    return ""

@get("/user/{id:int}")
def get_user(_, id: int):
    return str(id)

@post("/user")
def create_user(_):
    return ""

@get("/bench/plaintext")
def plaintext(_):
    return TEXT

@post("/bench/json")
def json_echo(request):
    body = getattr(request, "body", b"")
    return body

@get("/bench/query")
def query(request, seed: str = ""):
    return seed

@get("/bench/path/{id:str}")
def path_param(_, id: str):
    return id

@get("/bench/cached/plaintext")
def cached_plaintext(_):
    return TEXT

@get("/bench/cached/query")
def cached_query(request, key: str = ""):
    return CACHE.get(key, "")

def main():
    cpu_count = multiprocessing.cpu_count()
    (Oxapy(("0.0.0.0", 3000)).max_connections(1024).channel_capacity(1024)
     .attach(Router().routes([index, get_user, create_user, plaintext, json_echo, query, path_param, cached_plaintext, cached_query]))
     .run(workers=1, processes=cpu_count))

if __name__ == "__main__":
    main()
