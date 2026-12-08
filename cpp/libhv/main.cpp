#include <thread>
#include <unordered_map>
#include <string>

#include "hv/HttpServer.h"
#include "hv/hlog.h"

using namespace hv;

int main() {
    hlog_disable();

    HttpService router;
    router.enable_access_log = 0;

    router.GET("/", [](HttpRequest* req, HttpResponse* resp) {
        return 200;
    });

    router.GET("/user/{id}", [](HttpRequest* req, HttpResponse* resp) {
        return resp->String(req->GetParam("id"));
    });

    router.POST("/user", [](HttpRequest* req, HttpResponse* resp) {
        return 200;
    });

    static const std::string cached_plaintext = "Hello, World!";
    static const std::unordered_map<std::string, std::string> cached_queries = {
        {"abcdefgh", "abcdefgh"}, {"ijklmnop", "ijklmnop"}, {"qrstuvwx", "qrstuvwx"}
    };

    router.GET("/bench/plaintext", [](HttpRequest*, HttpResponse* resp) {
        return resp->String("Hello, World!");
    });
    router.POST("/bench/json", [](HttpRequest* req, HttpResponse* resp) {
        resp->content_type = "application/json";
        return resp->String(req->body);
    });
    router.GET("/bench/query", [](HttpRequest* req, HttpResponse* resp) {
        return resp->String(req->GetParam("seed"));
    });
    router.GET("/bench/path/{id}", [](HttpRequest* req, HttpResponse* resp) {
        return resp->String(req->GetParam("id"));
    });
    router.GET("/bench/cached/plaintext", [](HttpRequest*, HttpResponse* resp) {
        return resp->String(cached_plaintext);
    });
    router.GET("/bench/cached/query", [](HttpRequest* req, HttpResponse* resp) {
        auto it = cached_queries.find(req->GetParam("key"));
        if (it == cached_queries.end()) return 404;
        return resp->String(it->second);
    });

    HttpServer server;
    server.registerHttpService(&router);
    server.setHost("0.0.0.0");
    server.setPort(3000);
    server.setThreadNum(std::thread::hardware_concurrency());
    return server.run();
}


// Six additional benchmark workloads; cached-query uses a process-local map.
