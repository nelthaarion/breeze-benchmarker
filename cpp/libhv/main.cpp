#include <thread>\n#include <unordered_map>\n#include <string>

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

    static const std::string cached_plaintext = "Hello, World!";\n    static const std::unordered_map<std::string, std::string> cached_queries = {\n        {"abcdefgh", "abcdefgh"}, {"ijklmnop", "ijklmnop"}, {"qrstuvwx", "qrstuvwx"}\n    };\n\n    router.GET("/bench/plaintext", [](HttpRequest*, HttpResponse* resp) {\n        return resp->String("Hello, World!");\n    });\n    router.POST("/bench/json", [](HttpRequest* req, HttpResponse* resp) {\n        resp->content_type = "application/json";\n        return resp->String(req->body);\n    });\n    router.GET("/bench/query", [](HttpRequest* req, HttpResponse* resp) {\n        return resp->String(req->GetParam("seed"));\n    });\n    router.GET("/bench/path/{id}", [](HttpRequest* req, HttpResponse* resp) {\n        return resp->String(req->GetParam("id"));\n    });\n    router.GET("/bench/cached/plaintext", [&cached_plaintext](HttpRequest*, HttpResponse* resp) {\n        return resp->String(cached_plaintext);\n    });\n    router.GET("/bench/cached/query", [&cached_queries](HttpRequest* req, HttpResponse* resp) {\n        auto it = cached_queries.find(req->GetParam("key"));\n        if (it == cached_queries.end()) return 404;\n        return resp->String(it->second);\n    });\n\n    HttpServer server;
    server.registerHttpService(&router);
    server.setHost("0.0.0.0");
    server.setPort(3000);
    server.setThreadNum(std::thread::hardware_concurrency());
    return server.run();
}


// Six additional benchmark workloads; cached-query uses a process-local map.
