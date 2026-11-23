#include <apex.h>
#include "payload.h"

static void send_json(apex_res_t *res, const char *body, size_t len) {
    apex_res_header(res, "Content-Type", "application/json");
    apex_res_send(res, 200, body, len);
}

static void handle_plaintext(apex_req_t *req, apex_res_t *res) {
    (void)req;
    apex_res_header(res, "Content-Type", "text/plain; charset=utf-8");
    apex_res_send(res, 200, "Hello, World!", 13);
}

static void handle_json(apex_req_t *req, apex_res_t *res) {
    (void)req;
    char out[64];
    send_json(res, out, (size_t)pl_message(out, sizeof out));
}

static void handle_query(apex_req_t *req, apex_res_t *res) {
    char out[1024];
    send_json(res, out, (size_t)pl_query_json(req->query, req->query_len, out, sizeof out));
}

static void handle_route(apex_req_t *req, apex_res_t *res) {
    char id[64], out[128];
    size_t n = req->param_len < sizeof id - 1 ? req->param_len : sizeof id - 1;
    memcpy(id, req->param, n);
    id[n] = 0;
    send_json(res, out, (size_t)pl_route_json(id, out, sizeof out));
}

static void handle_post_json(apex_req_t *req, apex_res_t *res) {
    char *body = (char *)malloc(req->body_len + 1);
    memcpy(body, req->body, req->body_len);
    body[req->body_len] = 0;
    char out[2048];
    int n = pl_post_json(body, req->body_len, out, sizeof out);
    free(body);
    if (n < 0) { apex_res_send(res, 400, NULL, 0); return; }
    send_json(res, out, (size_t)n);
}

static void handle_headers(apex_req_t *req, apex_res_t *res) {
    const char *id = apex_req_header(req, "X-Bench-Id");
    const char *name = apex_req_header(req, "X-Bench-Name");
    if (!id) id = "";
    if (!name) name = "";
    char out[1024];
    int n = pl_headers_json(id, name, out, sizeof out);
    apex_res_header(res, "X-Echo-Id", id);
    send_json(res, out, (size_t)n);
}

static void handle_large(apex_req_t *req, apex_res_t *res) {
    size_t len;
    char *body = pl_large_json(req->query, req->query_len, &len);
    send_json(res, body, len);
    free(body);
}

int main(void) {
    apex_app_t *app = apex_create();
    if (!app) return 1;
    apex_get(app, "/plaintext", handle_plaintext);
    apex_get(app, "/json", handle_json);
    apex_get(app, "/query", handle_query);
    apex_get(app, "/route/:id", handle_route);
    apex_post(app, "/json", handle_post_json);
    apex_get(app, "/headers", handle_headers);
    apex_get(app, "/large-json", handle_large);
    int status = apex_run(app, pl_port());
    apex_destroy(app);
    return status;
}
