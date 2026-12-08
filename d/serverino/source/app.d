module app;

import serverino;
import std.datetime: seconds;
import std.algorithm: startsWith, max, canFind;
import std.parallelism: totalCPUs;

mixin ServerinoMain;

private immutable string[string] cachedQueries = [
    "abcdefgh": "abcdefgh",
    "ijklmnop": "ijklmnop",
    "qrstuvwx": "qrstuvwx"
];

@onServerInit ServerinoConfig configure()
{
    return ServerinoConfig
        .create()
        .setHttpTimeout(10.seconds)
        .enableKeepAlive(180.seconds)
        .addListener("0.0.0.0", 3000)
        .setDaemonInstances(max(1, totalCPUs * 3 / 4))
        .setWorkers(2)
        .enableWorkerBacklog(16);
}

@safe @endpoint @route!"/"
void index(Request req, Output output) {
    if (req.method == Request.Method.Get)
        output.status = 200;
}

@safe @endpoint @route!"/user"
void createUser(Request req, Output output) {
    if (req.method == Request.Method.Post)
        output.status = 200;
}

@safe @endpoint @route!(r => r.path.startsWith("/user/"))
void getUser(Request req, Output output) {
    if (req.method == Request.Method.Get)
        output ~= req.path[6..$];
}

@safe @endpoint @route!"/bench/plaintext"
void plaintext(Request req, Output output) {
    output.addHeader("content-type", "text/plain");
    output ~= "Hello, World!";
}

@safe @endpoint @route!"/bench/json"
void json(Request req, Output output) {
    if (req.method != Request.Method.Post) {
        output.status = 405;
        return;
    }
    output.addHeader("content-type", "application/json");
    output ~= req.body.data;
}

@safe @endpoint @route!"/bench/query"
void query(Request req, Output output) {
    output.addHeader("content-type", "text/plain");
    output ~= req.get.read("seed", "");
}

@safe @endpoint @route!(r => r.path.startsWith("/bench/path/"))
void pathParam(Request req, Output output) {
    auto id = req.path["/bench/path/".length..$];
    if (id.length == 0 || id.canFind('/')) {
        output.status = 404;
        return;
    }
    output.addHeader("content-type", "text/plain");
    output ~= id;
}

@safe @endpoint @route!"/bench/cached/plaintext"
void cachedPlaintext(Request req, Output output) {
    output.addHeader("content-type", "text/plain");
    output ~= "Hello, World!";
}

@safe @endpoint @route!"/bench/cached/query"
void cachedQuery(Request req, Output output) {
    auto key = req.get.read("key", "");
    auto value = key in cachedQueries;
    if (value is null) {
        output.status = 404;
        return;
    }
    output.addHeader("content-type", "text/plain");
    output ~= *value;
}
