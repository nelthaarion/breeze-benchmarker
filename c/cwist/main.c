#include <cwist/app.h>
#include <cwist/net/http/query.h>
#include <string.h>
static const char *cached_queries[] = {"abcdefgh", "ijklmnop", "qrstuvwx"};
static void set_type(cwist_http_response *res, const char *type) { cwist_http_response_header_add(res, "Content-Type", type); }
static void text(cwist_http_response *res, const char *body) {
    res->status_code = CWIST_HTTP_OK; set_type(res, "text/plain"); cwist_sstring_assign(res->body, body ? body : "");
}
static void root(cwist_http_request *req, cwist_http_response *res) { (void)req; text(res, ""); }
static void user_id(cwist_http_request *req, cwist_http_response *res) { text(res, cwist_query_map_get(req->path_params, "id")); }
static void user_post(cwist_http_request *req, cwist_http_response *res) { (void)req; text(res, ""); }
static void plaintext(cwist_http_request *req, cwist_http_response *res) { (void)req; text(res, "Hello, World!"); }
static void json_workload(cwist_http_request *req, cwist_http_response *res) {
    res->status_code = CWIST_HTTP_OK; set_type(res, "application/json");
    if (req->body) cwist_sstring_assign_len(res->body, req->body->data, req->body->size);
    else cwist_sstring_assign(res->body, "{}");
}
static void query_workload(cwist_http_request *req, cwist_http_response *res) { text(res, cwist_query_map_get(req->query_params, "seed")); }
static void path_workload(cwist_http_request *req, cwist_http_response *res) { text(res, cwist_query_map_get(req->path_params, "id")); }
static void cached_plaintext(cwist_http_request *req, cwist_http_response *res) { (void)req; text(res, "Hello, World!"); }
static void cached_query(cwist_http_request *req, cwist_http_response *res) {
    const char *key = cwist_query_map_get(req->query_params, "key");
    if (key) for (size_t i = 0; i < sizeof(cached_queries) / sizeof(cached_queries[0]); ++i)
        if (!strcmp(key, cached_queries[i])) { text(res, key); return; }
    res->status_code = CWIST_HTTP_NOT_FOUND; set_type(res, "text/plain"); cwist_sstring_assign(res->body, "");
}
int main(void) {
    cwist_app *app = cwist_app_create(); if (!app) return 1;
    cwist_app_get(app, "/", root); cwist_app_get(app, "/user/:id", user_id); cwist_app_post(app, "/user", user_post);
    cwist_app_get(app, "/bench/plaintext", plaintext); cwist_app_post(app, "/bench/json", json_workload);
    cwist_app_get(app, "/bench/query", query_workload); cwist_app_get(app, "/bench/path/:id", path_workload);
    cwist_app_get(app, "/bench/cached/plaintext", cached_plaintext); cwist_app_get(app, "/bench/cached/query", cached_query);
    cwist_app_listen(app, 3000); cwist_app_destroy(app); return 0;
}
