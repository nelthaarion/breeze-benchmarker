#include "lwan.h"
#include <string.h>
static const char *cached_queries[] = {"abcdefgh", "ijklmnop", "qrstuvwx"};
LWAN_HANDLER_ROUTE(root, "/") {
    if (request->url.len || lwan_request_get_method(request) != REQUEST_METHOD_GET) return HTTP_NOT_FOUND;
    response->mime_type = "text/plain"; return HTTP_OK;
}
LWAN_HANDLER_ROUTE(user_id, "/user/") {
    if (!request->url.len || lwan_request_get_method(request) != REQUEST_METHOD_GET) return HTTP_NOT_FOUND;
    response->mime_type = "text/plain";
    lwan_strbuf_set(response->buffer, request->url.value, request->url.len); return HTTP_OK;
}
LWAN_HANDLER_ROUTE(user, "/user") {
    if (request->url.len || lwan_request_get_method(request) != REQUEST_METHOD_POST) return HTTP_NOT_FOUND;
    response->mime_type = "text/plain"; return HTTP_OK;
}
LWAN_HANDLER_ROUTE(bench, "/bench/") {
    const char *path = request->url.value; size_t len = request->url.len;
    response->mime_type = "text/plain";
    if (lwan_request_get_method(request) == REQUEST_METHOD_GET && len == 9 && !memcmp(path, "plaintext", 9)) {
        lwan_strbuf_set(response->buffer, "Hello, World!", 13); return HTTP_OK;
    }
    if (lwan_request_get_method(request) == REQUEST_METHOD_POST && len == 4 && !memcmp(path, "json", 4)) {
        const struct lwan_value *body = lwan_request_get_request_body(request);
        response->mime_type = "application/json";
        if (body && body->value) lwan_strbuf_set(response->buffer, body->value, body->len);
        else lwan_strbuf_set(response->buffer, "{}", 2);
        return HTTP_OK;
    }
    if (lwan_request_get_method(request) == REQUEST_METHOD_GET && len == 5 && !memcmp(path, "query", 5)) {
        const char *seed = lwan_request_get_query_param(request, "seed");
        if (seed) lwan_strbuf_set(response->buffer, seed, strlen(seed)); return HTTP_OK;
    }
    if (lwan_request_get_method(request) == REQUEST_METHOD_GET && len > 5 && !memcmp(path, "path/", 5)) {
        lwan_strbuf_set(response->buffer, path + 5, len - 5); return HTTP_OK;
    }
    if (lwan_request_get_method(request) == REQUEST_METHOD_GET && len == 15 && !memcmp(path, "cached/plaintext", 15)) {
        lwan_strbuf_set(response->buffer, "Hello, World!", 13); return HTTP_OK;
    }
    if (lwan_request_get_method(request) == REQUEST_METHOD_GET && len == 12 && !memcmp(path, "cached/query", 12)) {
        const char *key = lwan_request_get_query_param(request, "key");
        if (key) for (size_t i = 0; i < sizeof(cached_queries) / sizeof(cached_queries[0]); ++i)
            if (!strcmp(key, cached_queries[i])) { lwan_strbuf_set(response->buffer, key, strlen(key)); return HTTP_OK; }
        return HTTP_NOT_FOUND;
    }
    return HTTP_NOT_FOUND;
}
int main(void) {
    struct lwan_config config = *lwan_get_default_config(); struct lwan l;
    config.listener = "0.0.0.0:3000"; config.quiet = true;
    lwan_init_with_config(&l, &config); lwan_detect_url_map(&l); lwan_main_loop(&l); lwan_shutdown(&l);
    return 0;
}
