#include <iostream>
#include <string>
#include <thread>
#include <unordered_map>
#include <vector>

#include "App.h"

/* uWebSockets is single threaded: one isolated App (and event loop) per
 * worker thread, all listening on the same port via SO_REUSEPORT. */
static void serve() {
    static const std::string cached_plaintext = "Hello, World!";
    static const std::unordered_map<std::string, std::string> cached_queries = {
        {"abcdefgh", "abcdefgh"},
        {"ijklmnop", "ijklmnop"},
        {"qrstuvwx", "qrstuvwx"}
    };

    uWS::App()
        .get("/", [](auto *res, auto * /*req*/) {
            res->end();
        })
        .get("/user/:id", [](auto *res, auto *req) {
            res->end(req->getParameter(0));
        })
        .post("/user", [](auto *res, auto * /*req*/) {
            res->end();
        })
        .get("/bench/plaintext", [](auto *res, auto * /*req*/) {
            res->end("Hello, World!");
        })
        .post("/bench/json", [](auto *res, auto * /*req*/) {
            res->writeHeader("Content-Type", "application/json");
            res->onData([res, body = std::string{}](std::string_view chunk, bool last) mutable {
                body.append(chunk.data(), chunk.size());
                if (last) res->end(body);
            });
        })
        .get("/bench/query", [](auto *res, auto *req) {
            res->end(req->getQuery("seed"));
        })
        .get("/bench/path/:id", [](auto *res, auto *req) {
            res->end(req->getParameter(0));
        })
        .get("/bench/cached/plaintext", [&cached_plaintext](auto *res, auto * /*req*/) {
            res->end(cached_plaintext);
        })
        .get("/bench/cached/query", [&cached_queries](auto *res, auto *req) {
            auto it = cached_queries.find(std::string(req->getQuery("key")));
            if (it == cached_queries.end()) {
                res->writeStatus("404 Not Found")->end();
                return;
            }
            res->end(it->second);
        })
        .listen("0.0.0.0", 3000, [](auto *listen_socket) {
            if (!listen_socket) {
                std::cerr << "Failed to listen on port 3000" << std::endl;
            }
        })
        .run();
}

int main() {
    unsigned int concurrency = std::thread::hardware_concurrency();
    if (concurrency == 0) concurrency = 1;

    std::vector<std::thread> threads;
    threads.reserve(concurrency > 0 ? concurrency - 1 : 0);
    for (unsigned int i = 1; i < concurrency; i++) {
        threads.emplace_back(serve);
    }
    serve();

    for (auto &thread : threads) {
        thread.join();
    }
    return 0;
}
