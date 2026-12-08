#ifndef MyController_hpp
#define MyController_hpp

#include "oatpp/web/server/api/ApiController.hpp"
#include "oatpp/core/macro/codegen.hpp"
#include "oatpp/core/macro/component.hpp"
#include <unordered_map>

#include OATPP_CODEGEN_BEGIN(ApiController) //<-- Begin Codegen

/**
 * Sample Api Controller.
 */
class MyController : public oatpp::web::server::api::ApiController {
public:

  MyController(OATPP_COMPONENT(std::shared_ptr<ObjectMapper>, objectMapper))
    : oatpp::web::server::api::ApiController(objectMapper)
  {}

  ENDPOINT("GET", "/", root) {
    auto response = createResponse(Status::CODE_200, "");
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("POST", "/user", postUser) {
    auto response = createResponse(Status::CODE_200, "");
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("GET", "/user/{userId}", getUser, PATH(String, userId)) {
    auto response = createResponse(Status::CODE_200, userId);
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("GET", "/bench/plaintext", plaintext) {
    auto response = createResponse(Status::CODE_200, "Hello, World!");
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("POST", "/bench/json", jsonWorkload, BODY_STRING(String, body)) {
    auto response = createResponse(Status::CODE_200, body);
    response->putHeader("Content-Type", "application/json");
    return response;
  }

  ENDPOINT("GET", "/bench/query", queryWorkload, QUERY(String, seed)) {
    auto response = createResponse(Status::CODE_200, seed);
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("GET", "/bench/path/{id}", pathWorkload, PATH(String, id)) {
    auto response = createResponse(Status::CODE_200, id);
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("GET", "/bench/cached/plaintext", cachedPlaintext) {
    auto response = createResponse(Status::CODE_200, "Hello, World!");
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

  ENDPOINT("GET", "/bench/cached/query", cachedQuery, QUERY(String, key)) {
    static const std::unordered_map<std::string, std::string> cache = {
      {"abcdefgh", "abcdefgh"}, {"ijklmnop", "ijklmnop"}, {"qrstuvwx", "qrstuvwx"}
    };
    auto it = cache.find(key->c_str());
    if (it == cache.end()) {
      auto response = createResponse(Status::CODE_404, "");
      response->putHeader("Content-Type", "text/plain");
      return response;
    }
    auto response = createResponse(Status::CODE_200, it->second);
    response->putHeader("Content-Type", "text/plain");
    return response;
  }

};

#include OATPP_CODEGEN_END(ApiController) //<-- End Codegen

#endif /* MyController_hpp */
