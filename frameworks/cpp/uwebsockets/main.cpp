#include "App.h"
#include <cstring>
#include <string>
#include <thread>
#include <unordered_map>
#include <vector>
#include "payload.h"

using Res = uWS::HttpResponse<false>;

static void send_json(Res *res, const char *body, size_t len) {
    res->writeHeader("Content-Type", "application/json")->end(std::string_view(body, len));
}

/* --- cached routes --- */

/* The complete plaintext payload, prepared before the server starts (a static
 * in the binary); the /cached-plaintext handler only replays it. */
static const char cached_plaintext[] = "Hello, World!";

/* A bounded cache of complete serialized JSON responses, one per worker:
 * every worker thread runs its own uWS::App with its own event loop, so the
 * map is only ever touched by one thread and needs no lock. The key is
 * "name\x01<age>" and covers every input the /query response depends on (the
 * exact name and the parsed age, the same two parameters /query reads); the
 * value is the exact JSON body the /query computation produces for that pair.
 * One arbitrary entry is evicted when the capacity is reached, which bounds
 * memory; the benchmark's ~256-key working set never reaches it. */
struct QueryCache {
    static constexpr size_t cap = 8192;
    std::unordered_map<std::string, std::string> m;

    bool get(const std::string &key, std::string &out) const {
        auto it = m.find(key);
        if (it == m.end()) return false;
        out = it->second;
        return true;
    }

    void put(const std::string &key, const std::string &body) {
        if (m.size() >= cap) {
            /* bound the cache: drop one arbitrary entry */
            m.erase(m.begin());
        }
        m[key] = body;
    }
};

/* The cached-query response: the cached serialized JSON for (name, age), built
 * on a miss exactly like /query builds it. */
static std::string cached_query(std::string_view raw_query, QueryCache &cache) {
    char name[256], age[64], out[1024];
    pl_query(raw_query.data(), raw_query.size(), "name", name, sizeof name);
    pl_query(raw_query.data(), raw_query.size(), "age", age, sizeof age);
    std::string key = std::string(name);
    key.push_back('\x01');
    key += std::to_string(pl_int(age));
    std::string hit;
    if (cache.get(key, hit)) return hit;
    int n = pl_query_json(raw_query.data(), raw_query.size(), out, sizeof out);
    std::string body(out, n > 0 ? (size_t)n : 0);
    cache.put(key, body);
    return body;
}

static void run_worker() {
    /* One cache per worker: this thread's App and event loop own it alone. */
    QueryCache query_cache;
    uWS::App()
        .get("/plaintext", [](auto *res, auto *) {
            res->writeHeader("Content-Type", "text/plain; charset=utf-8")->end("Hello, World!");
        })
        .get("/json", [](auto *res, auto *) {
            char out[64];
            send_json(res, out, (size_t)pl_message(out, sizeof out));
        })
        .get("/query", [](auto *res, auto *req) {
            std::string_view q = req->getQuery();
            std::string qs(q);
            char out[1024];
            send_json(res, out, (size_t)pl_query_json(qs.data(), qs.size(), out, sizeof out));
        })
        .get("/route/:id", [](auto *res, auto *req) {
            std::string id(req->getParameter(0));
            char out[128];
            send_json(res, out, (size_t)pl_route_json(id.c_str(), out, sizeof out));
        })
        .post("/json", [](auto *res, auto *) {
            auto buffer = std::make_shared<std::string>();
            res->onAborted([]() {});
            res->onData([res, buffer](std::string_view chunk, bool last) {
                buffer->append(chunk);
                if (!last) return;
                char out[2048];
                int n = pl_post_json(buffer->c_str(), buffer->size(), out, sizeof out);
                if (n < 0) { res->writeStatus("400 Bad Request")->end(); return; }
                send_json(res, out, (size_t)n);
            });
        })
        .get("/headers", [](auto *res, auto *req) {
            std::string id(req->getHeader("x-bench-id"));
            std::string name(req->getHeader("x-bench-name"));
            char out[1024];
            int n = pl_headers_json(id.c_str(), name.c_str(), out, sizeof out);
            res->writeHeader("X-Echo-Id", id);
            send_json(res, out, (size_t)n);
        })
        .get("/cached-plaintext", [](auto *res, auto *) {
            res->writeHeader("Content-Type", "text/plain; charset=utf-8")->end(std::string_view(cached_plaintext, sizeof(cached_plaintext) - 1));
        })
        .get("/cached-query", [&query_cache](auto *res, auto *req) {
            std::string body = cached_query(req->getQuery(), query_cache);
            send_json(res, body.data(), body.size());
        })
        .any("/*", [](auto *res, auto *) { res->writeStatus("404 Not Found")->end(); })
        .listen(pl_port(), [](auto *token) {
            if (!token) { fprintf(stderr, "listen failed\n"); exit(1); }
        })
        .run();
}

int main() {
    unsigned n = std::thread::hardware_concurrency();
    if (n == 0) n = 1;
    std::vector<std::thread> threads;
    for (unsigned i = 1; i < n; i++) threads.emplace_back(run_worker);
    run_worker();
    for (auto &t : threads) t.join();
    return 0;
}
