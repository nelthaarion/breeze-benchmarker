import os
import veil

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

@veil.get("/", offload=False)
def index():
    return ""

@veil.get("/user/{id}", offload=False)
def user_info(id: str):
    return id

@veil.post("/user", offload=False)
def user():
    return ""

@veil.get("/bench/plaintext", offload=False)
def plaintext():
    return TEXT

@veil.post("/bench/json", offload=False)
def json_echo(body: bytes = b'{"ok":true}'):
    return body

@veil.get("/bench/query", offload=False)
def query(seed: str = ""):
    return seed

@veil.get("/bench/path/{id}", offload=False)
def path_param(id: str):
    return id

@veil.get("/bench/cached/plaintext", offload=False)
def cached_plaintext():
    return TEXT

@veil.get("/bench/cached/query", offload=False)
def cached_query(key: str = ""):
    return CACHE.get(key, "")

veil.run(listen_cleartext="0.0.0.0:3000", threads=len(os.sched_getaffinity(0)), openapi=False, overrides={"access_log.enabled": False})
