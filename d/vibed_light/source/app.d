import vibe.core.core : runApplication, runWorkerTaskDist, setupWorkerThreads;
import vibe.http.server;
import vibe.http.router;
import vibe.stream.operations : readAllUTF8;

import std.parallelism: totalCPUs;

private immutable string[string] cachedQueries = [
    "abcdefgh": "abcdefgh",
    "ijklmnop": "ijklmnop",
    "qrstuvwx": "qrstuvwx"
];

void handleGetUser(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody(req.params["id"], "text/plain");
}

void handlePostUser(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody("", "text/plain");
}

void handleRoot(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody("", "text/plain");
}

void handlePlaintext(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody("Hello, World!", "text/plain");
}

void handleJson(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    auto body = req.bodyReader.readAllUTF8();
    res.writeBody(body, "application/json");
}

void handleQuery(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody(req.query.get("seed", ""), "text/plain");
}

void handlePath(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody(req.params["id"], "text/plain");
}

void handleCachedPlaintext(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    res.writeBody("Hello, World!", "text/plain");
}

void handleCachedQuery(scope HTTPServerRequest req, scope HTTPServerResponse res)
{
    auto key = req.query.get("key", "");
    auto value = key in cachedQueries;
    if (value is null) {
        res.writeBody("", 404, "text/plain");
        return;
    }
    res.writeBody(*value, "text/plain");
}

void main()
{
    setupWorkerThreads(totalCPUs);
    runWorkerTaskDist(() nothrow {
        try {
            auto settings = new HTTPServerSettings;
            settings.port = 3000;
            settings.bindAddresses = ["0.0.0.0"];
            settings.options |= HTTPServerOption.reusePort;

            auto router = new URLRouter;

            router
                .post("/user", &handlePostUser)
                .get("/user/:id", &handleGetUser)
                .get("/", &handleRoot)
                .get("/bench/plaintext", &handlePlaintext)
                .post("/bench/json", &handleJson)
                .get("/bench/query", &handleQuery)
                .get("/bench/path/:id", &handlePath)
                .get("/bench/cached/plaintext", &handleCachedPlaintext)
                .get("/bench/cached/query", &handleCachedQuery);

            router.rebuild();
            listenHTTP(settings, router);
        } catch (Exception e) assert(false, e.msg);
    });
    runApplication();
}
