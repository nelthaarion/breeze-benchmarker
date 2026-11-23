#include "lwan.h"
#include "payload.h"

static enum lwan_http_status json_reply(struct lwan_response *response, const char *body, size_t len) {
    response->mime_type = "application/json";
    lwan_strbuf_set(response->buffer, body, len);
    return HTTP_OK;
}

static bool is_get(struct lwan_request *request) { return lwan_request_get_method(request) == REQUEST_METHOD_GET; }

LWAN_HANDLER_ROUTE(plaintext, "/plaintext")
{
    if (request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    response->mime_type = "text/plain; charset=utf-8";
    lwan_strbuf_set_static(response->buffer, "Hello, World!", 13);
    return HTTP_OK;
}

LWAN_HANDLER_ROUTE(message, "/json")
{
    if (request->url.len) return HTTP_NOT_FOUND;
    char out[2048];
    if (lwan_request_get_method(request) == REQUEST_METHOD_POST) {
        struct lwan_value *b = &request->helper->body_data;
        char *body = (char *)malloc(b->len + 1);
        memcpy(body, b->value, b->len);
        body[b->len] = 0;
        int n = pl_post_json(body, b->len, out, sizeof out);
        free(body);
        if (n < 0) return HTTP_BAD_REQUEST;
        return json_reply(response, out, (size_t)n);
    }
    if (!is_get(request)) return HTTP_NOT_ALLOWED;
    return json_reply(response, out, (size_t)pl_message(out, sizeof out));
}

LWAN_HANDLER_ROUTE(query, "/query")
{
    if (request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    char name[256], age[64], out[1024];
    const char *n = lwan_request_get_query_param(request, "name");
    const char *a = lwan_request_get_query_param(request, "age");
    snprintf(name, sizeof name, "%s", n ? n : "");
    snprintf(age, sizeof age, "%s", a ? a : "");
    char q[512];
    int ql = snprintf(q, sizeof q, "name=%s&age=%s", name, age);
    return json_reply(response, out, (size_t)pl_query_json(q, (size_t)ql, out, sizeof out));
}

LWAN_HANDLER_ROUTE(route, "/route/")
{
    if (!request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    char id[64], out[128];
    size_t n = request->url.len < sizeof id - 1 ? request->url.len : sizeof id - 1;
    memcpy(id, request->url.value, n);
    id[n] = 0;
    return json_reply(response, out, (size_t)pl_route_json(id, out, sizeof out));
}

LWAN_HANDLER_ROUTE(headers, "/headers")
{
    if (request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    const char *id = lwan_request_get_header(request, "X-Bench-Id");
    const char *name = lwan_request_get_header(request, "X-Bench-Name");
    if (!id) id = "";
    if (!name) name = "";
    char out[1024];
    int n = pl_headers_json(id, name, out, sizeof out);
    struct lwan_key_value *hdr = coro_malloc(request->conn->coro, sizeof(struct lwan_key_value) * 2);
    hdr[0].key = (char *)"X-Echo-Id";
    hdr[0].value = coro_strdup(request->conn->coro, id);
    hdr[1].key = NULL;
    hdr[1].value = NULL;
    response->headers = hdr;
    return json_reply(response, out, (size_t)n);
}

LWAN_HANDLER_ROUTE(large, "/large-json")
{
    if (request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    const char *n = lwan_request_get_query_param(request, "n");
    const char *s = lwan_request_get_query_param(request, "seed");
    char q[256];
    int ql = snprintf(q, sizeof q, "n=%s&seed=%s", n ? n : "0", s ? s : "0");
    size_t len;
    char *body = pl_large_json(q, (size_t)ql, &len);
    enum lwan_http_status st = json_reply(response, body, len);
    free(body);
    return st;
}

int main(void)
{
    struct lwan_config config = *lwan_get_default_config();
    struct lwan l;
    char listener[32];
    snprintf(listener, sizeof listener, "0.0.0.0:%d", pl_port());
    config.listener = listener;
    config.quiet = true;
    lwan_init_with_config(&l, &config);
    lwan_detect_url_map(&l);
    lwan_main_loop(&l);
    lwan_shutdown(&l);
    return 0;
}
