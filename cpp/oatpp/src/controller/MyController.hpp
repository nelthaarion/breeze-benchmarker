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
  
   MyController(OATPP_COMPONENT(std::shared_ptr<ObjectMapper>, objectMapper) /* Inject object mapper */)
    : oatpp::web::server::api::ApiController(objectMapper)
  {}

  ENDPOINT("GET", "/", root) {
    return createResponse(Status::CODE_200, "");
  }
  
  ENDPOINT("POST", "/user", postUser) {
    return createResponse(Status::CODE_200, "");
  }

  ENDPOINT("GET", "/user/{userId}", getUser,
          PATH(String, userId)) {
    return createResponse(Status::CODE_200, userId);
  }

  ENDPOINT("GET", "/bench/plaintext", plaintext) {
    return createResponse(Status::CODE_200, "Hello, World!");
  }

  ENDPOINT("POST", "/bench/json", jsonWorkload, BODY_STRING(String, body)) {
    auto response = createResponse(Status::CODE_200, body);
    response->putHeader("Content-Type", "application/json");
    return response;
  }

  ENDPOINT("GET", "/bench/query", queryWorkload, QUERY(String, seed)) {
    return createResponse(Status::CODE_200, seed);
  }

  ENDPOINT("GET", "/bench/path/{id}", pathWorkload, PATH(String, id)) {
    return createResponse(Status::CODE_200, id);
  }

  ENDPOINT("GET", "/bench/cached/plaintext", cachedPlaintext) {
    return createResponse(Status::CODE_200, "Hello, World!");
  }

  ENDPOINT("GET", "/bench/cached/query", cachedQuery, QUERY(String, key)) {
    static const std::unordered_map<std::string, std::string> cache = {
      {"abcdefgh", "abcdefgh"}, {"ijklmnop", "ijklmnop"}, {"qrstuvwx", "qrstuvwx"}
    };
    auto it = cache.find(key->c_str());
    if (it == cache.end()) return createResponse(Status::CODE_404, "");
    return createResponse(Status::CODE_200, it->second);
  }
  
};

#include OATPP_CODEGEN_END(ApiController) //<-- End Codegen

#endif /* MyController_hpp */
