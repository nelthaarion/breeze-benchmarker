from masonite.routes import Route

ROUTES = [
    Route.get("/", "UserController@index"),
    Route.get("/user/@id:int", "UserController@show"),
    Route.post("/user", "UserController@create"),
    Route.get("/bench/plaintext", "UserController@plaintext"),
    Route.post("/bench/json", "UserController@json_echo"),
    Route.get("/bench/query", "UserController@query"),
    Route.get("/bench/path/@id", "UserController@path"),
    Route.get("/bench/cached/plaintext", "UserController@cached_plaintext"),
    Route.get("/bench/cached/query", "UserController@cached_query"),
]
