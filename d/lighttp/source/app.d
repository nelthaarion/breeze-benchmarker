import lighttp;

void main(string[] args) {
    Server server = new Server();
    server.host("0.0.0.0", 3000);
    server.router.add(new Router());
    server.run();
}

final class Router
{
    private immutable string[string] cachedQueries = [
        "abcdefgh": "abcdefgh",
        "ijklmnop": "ijklmnop",
        "qrstuvwx": "qrstuvwx"
    ];

    @Get("")
    get(ServerResponse response) {
        response.contentType = "text/plain";
        response.body = "";
    }

    @Get("user", "([0-9]+)")
    getUser(ServerResponse response, string userId) {
        response.contentType = "text/plain";
        response.body = userId;
    }

    @Post("user")
    post(ServerResponse response) {
        response.contentType = "text/plain";
        response.body = "";
    }

    @Get("bench/plaintext")
    plaintext(ServerResponse response) {
        response.contentType = "text/plain";
        response.body = "Hello, World!";
    }

    @Post("bench/json")
    json(ServerRequest request, ServerResponse response) {
        response.contentType = "application/json";
        response.body = request.body_;
    }

    @Get("bench/query")
    query(ServerRequest request, ServerResponse response) {
        response.contentType = "text/plain";
        auto seed = "seed" in request.url.queryParams;
        response.body = seed is null ? "" : *seed;
    }

    @Get("bench/path", "([^/]+)")
    path(ServerResponse response, string id) {
        response.contentType = "text/plain";
        response.body = id;
    }

    @Get("bench/cached/plaintext")
    cachedPlaintext(ServerResponse response) {
        response.contentType = "text/plain";
        response.body = "Hello, World!";
    }

    @Get("bench/cached/query")
    cachedQuery(ServerRequest request, ServerResponse response) {
        auto key = "key" in request.url.queryParams;
        auto value = key is null ? null : *key in cachedQueries;
        if (value is null) {
            response.status = StatusCodes.notFound;
            response.contentType = "text/plain";
            response.body = "";
            return;
        }

        response.contentType = "text/plain";
        response.body = *value;
    }
}
