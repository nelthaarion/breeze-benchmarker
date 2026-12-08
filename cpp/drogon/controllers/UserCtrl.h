#pragma once
#include <drogon/HttpController.h>
#include <unordered_map>
using namespace drogon;
class UserCtrl : public drogon::HttpController<UserCtrl>
{
  public:
    METHOD_LIST_BEGIN
    ADD_METHOD_TO(UserCtrl::getUser, "/user/{1}", Get);
    ADD_METHOD_TO(UserCtrl::addUser, "/user", Post);
    ADD_METHOD_TO(UserCtrl::plaintext, "/bench/plaintext", Get);
    ADD_METHOD_TO(UserCtrl::jsonWorkload, "/bench/json", Post);
    ADD_METHOD_TO(UserCtrl::queryWorkload, "/bench/query", Get);
    ADD_METHOD_TO(UserCtrl::pathWorkload, "/bench/path/{1}", Get);
    ADD_METHOD_TO(UserCtrl::cachedPlaintext, "/bench/cached/plaintext", Get);
    ADD_METHOD_TO(UserCtrl::cachedQuery, "/bench/cached/query", Get);

    METHOD_LIST_END
    void getUser(const HttpRequestPtr &req,
                 std::function<void(const HttpResponsePtr &)> &&callback,
                 std::string &&id);
    void addUser(const HttpRequestPtr &req,
                 std::function<void(const HttpResponsePtr &)> &&callback);
    void plaintext(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback);
    void jsonWorkload(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback);
    void queryWorkload(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback);
    void pathWorkload(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback, std::string &&id);
    void cachedPlaintext(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback);
    void cachedQuery(const HttpRequestPtr &req, std::function<void(const HttpResponsePtr &)> &&callback);
};
