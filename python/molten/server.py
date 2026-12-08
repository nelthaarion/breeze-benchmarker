from molten import App, Route, HTTP_200, Response

TEXT = "Hello, World!"
CACHE = {"abcdefgh": "abcdefgh"}

def index():
    return Response(HTTP_200, content="")

def get_user(id: int):
    return Response(HTTP_200, content=f"{id}")

def create_user():
    return Response(HTTP_200, content="")

def plaintext():
    return Response(HTTP_200, content=TEXT)

def json_echo(request):
    return Response(HTTP_200, content=request.body, headers={"Content-Type": "application/json"})

def query(request):
    return Response(HTTP_200, content=request.query.get("seed", ""))

def path_param(id: str):
    return Response(HTTP_200, content=id)

def cached_plaintext():
    return Response(HTTP_200, content=TEXT)

def cached_query(request):
    return Response(HTTP_200, content=CACHE.get(request.query.get("key", ""), ""))

app = App(routes=[
    Route("/", index),
    Route("/user/{id}", get_user),
    Route("/user", create_user, method="POST"),
    Route("/bench/plaintext", plaintext),
    Route("/bench/json", json_echo, method="POST"),
    Route("/bench/query", query),
    Route("/bench/path/{id}", path_param),
    Route("/bench/cached/plaintext", cached_plaintext),
    Route("/bench/cached/query", cached_query),
])
