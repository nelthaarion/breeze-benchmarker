#include "App.h"
#include <string>
#include <thread>
#include <vector>
#include "payload.h"

using Res = uWS::HttpResponse<false>;

static void send_json(Res *res, const char *body, size_t len) {
    res->writeHeader("Content-Type", "application/json")->end(std::string_view(body, len));
}

static void run_worker() {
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
        .get("/large-json", [](auto *res, auto *req) {
            std::string qs(req->getQuery());
            size_t len;
            char *body = pl_large_json(qs.data(), qs.size(), &len);
            send_json(res, body, len);
            free(body);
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
