#include "UserCtrl.h"
// add definition of your processing function here
void UserCtrl::getUser(const HttpRequestPtr &req,
                       std::function<void(const HttpResponsePtr &)> &&callback,
                       std::string &&id)
{
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody(std::move(id));
    resp->setContentTypeCodeAndCustomString(CT_TEXT_PLAIN,
                                            "Content-Type: text/plain\r\n");
    callback(resp);
}
void UserCtrl::addUser(const HttpRequestPtr &req,
                       std::function<void(const HttpResponsePtr &)> &&callback)
{
    auto resp = HttpResponse::newHttpResponse();
    resp->setContentTypeCodeAndCustomString(CT_TEXT_PLAIN,
                                            "Content-Type: text/plain\r\n");
    callback(resp);
}

void UserCtrl::plaintext(const HttpRequestPtr &, std::function<void(const HttpResponsePtr &)> &&callback) {
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody("Hello, World!");
    resp->setContentTypeCode(CT_TEXT_PLAIN);
    callback(resp);
}
void UserCtrl::jsonWorkload(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback) {
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody(req->body());
    resp->setContentTypeCode(CT_APPLICATION_JSON);
    callback(resp);
}
void UserCtrl::queryWorkload(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback) {
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody(req->getParameter("seed"));
    resp->setContentTypeCode(CT_TEXT_PLAIN);
    callback(resp);
}
void UserCtrl::pathWorkload(const HttpRequestPtr &, std::function<void(const HttpResponsePtr &)> &&callback, std::string &&id) {
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody(std::move(id));
    resp->setContentTypeCode(CT_TEXT_PLAIN);
    callback(resp);
}
void UserCtrl::cachedPlaintext(const HttpRequestPtr &, std::function<void(const HttpResponsePtr &)> &&callback) {
    static const std::string cached = "Hello, World!";
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody(cached);
    resp->setContentTypeCode(CT_TEXT_PLAIN);
    callback(resp);
}
void UserCtrl::cachedQuery(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback) {
    static const std::unordered_map<std::string, std::string> cache = {
        {"abcdefgh","abcdefgh"},{"ijklmnop","ijklmnop"},{"qrstuvwx","qrstuvwx"}
    };
    auto it = cache.find(req->getParameter("key"));
    if (it == cache.end()) {
        auto notFound = HttpResponse::newHttpResponse();
        notFound->setStatusCode(k404NotFound);
        notFound->setContentTypeCode(CT_TEXT_PLAIN);
        callback(notFound);
        return;
    }
    auto resp = HttpResponse::newHttpResponse();
    resp->setBody(it->second);
    resp->setContentTypeCode(CT_TEXT_PLAIN);
    callback(resp);
}
