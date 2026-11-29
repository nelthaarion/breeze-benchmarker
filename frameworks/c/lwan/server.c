#include "lwan.h"
#include "payload.h"

#include <pthread.h>

static enum lwan_http_status json_reply(struct lwan_response *response, const char *body, size_t len) {
    response->mime_type = "application/json";
    lwan_strbuf_set(response->buffer, body, len);
    return HTTP_OK;
}

static bool is_get(struct lwan_request *request) { return lwan_request_get_method(request) == REQUEST_METHOD_GET; }

/* --- cached routes --- */

/* The complete plaintext payload, prepared before the server starts (a static
 * in the binary); the /cached-plaintext handler only replays it. */
static const char cached_plaintext[] = "Hello, World!";

/* A bounded, thread-safe cache of complete serialized JSON responses (lwan
 * runs one handler thread per CPU). The key is "name\x01<age>" and covers
 * every input the /query response depends on (the exact name and the parsed
 * age, the same two parameters /query reads); the value is the exact JSON body
 * the /query computation produces for that pair. Fixed capacity: when the
 * table is full one arbitrary entry is evicted, which bounds memory; the
 * benchmark's ~256-key working set never reaches it. Keys or values that do
 * not fit the fixed slot sizes bypass the cache (computed per request), so
 * correctness never depends on truncation. */
#define CACHE_SLOTS 8192u
#define CACHE_KEY_MAX 48u
#define CACHE_VAL_MAX 128u

struct cache_slot {
    char key[CACHE_KEY_MAX];
    char val[CACHE_VAL_MAX];
    size_t val_len;
    int used;
};

static struct cache_slot cache_table[CACHE_SLOTS];
static size_t cache_count;
static pthread_mutex_t cache_mu = PTHREAD_MUTEX_INITIALIZER;

static unsigned long cache_hash(const char *s, size_t n) {
    unsigned long h = 5381;
    for (size_t i = 0; i < n; i++) h = h * 33u + (unsigned char)s[i];
    return h;
}

/* Hit: copies the cached body into out (the table is only ever touched while
 * the mutex is held, so a value is never freed under a reader). */
static int cache_get(const char *key, size_t key_len, char *out, size_t outsz) {
    int found = 0;
    pthread_mutex_lock(&cache_mu);
    unsigned long h = cache_hash(key, key_len);
    for (unsigned long i = h % CACHE_SLOTS, probes = 0; probes < CACHE_SLOTS; probes++, i = (i + 1) % CACHE_SLOTS) {
        const struct cache_slot *s = &cache_table[i];
        if (!s->used) break;
        if (strlen(s->key) == key_len && memcmp(s->key, key, key_len) == 0) {
            if (s->val_len <= outsz - 1) {
                memcpy(out, s->val, s->val_len);
                out[s->val_len] = 0;
                found = (int)s->val_len;
            }
            break;
        }
    }
    pthread_mutex_unlock(&cache_mu);
    return found;
}

/* Miss path: keep the body under the parsed (name, age) key. */
static void cache_put(const char *key, size_t key_len, const char *body, size_t body_len) {
    if (key_len >= CACHE_KEY_MAX || body_len >= CACHE_VAL_MAX) return; /* too large to cache */
    pthread_mutex_lock(&cache_mu);
    unsigned long h = cache_hash(key, key_len);
    unsigned long victim = h % CACHE_SLOTS;
    int replaced = 0;
    for (unsigned long i = victim, probes = 0; probes < CACHE_SLOTS; probes++, i = (i + 1) % CACHE_SLOTS) {
        struct cache_slot *s = &cache_table[i];
        if (!s->used) { victim = i; break; }                    /* empty slot: use it */
        if (strlen(s->key) == key_len && memcmp(s->key, key, key_len) == 0) {
            victim = i; replaced = 1; break;                    /* same key: overwrite */
        }
    }
    if (!replaced && cache_count >= CACHE_SLOTS) {
        /* bound the cache: evict one arbitrary entry */
        if (cache_table[victim].used) cache_count--;
    }
    struct cache_slot *s = &cache_table[victim];
    if (!s->used) cache_count++;
    memcpy(s->key, key, key_len);
    s->key[key_len] = 0;
    memcpy(s->val, body, body_len);
    s->val_len = body_len;
    s->used = 1;
    pthread_mutex_unlock(&cache_mu);
}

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
        const struct lwan_value *b = lwan_request_get_request_body(request);
        if (!b) return HTTP_BAD_REQUEST;
        char *body = (char *)malloc(b->len + 1);
        if (!body) return HTTP_INTERNAL_ERROR;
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

LWAN_HANDLER_ROUTE(cached_plaintext, "/cached-plaintext")
{
    if (request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    response->mime_type = "text/plain; charset=utf-8";
    lwan_strbuf_set_static(response->buffer, cached_plaintext, sizeof(cached_plaintext) - 1);
    return HTTP_OK;
}

LWAN_HANDLER_ROUTE(cached_query, "/cached-query")
{
    if (request->url.len || !is_get(request)) return HTTP_NOT_FOUND;
    char name[256], age[64], out[1024];
    const char *n = lwan_request_get_query_param(request, "name");
    const char *a = lwan_request_get_query_param(request, "age");
    snprintf(name, sizeof name, "%s", n ? n : "");
    snprintf(age, sizeof age, "%s", a ? a : "");
    /* Cache under the parsed age, exactly like the response depends on it. */
    char key[CACHE_KEY_MAX];
    int kl = snprintf(key, sizeof key, "%s\x01%lld", name, pl_int(age));
    if (kl > 0 && (size_t)kl < sizeof key) {
        int hit = cache_get(key, (size_t)kl, out, sizeof out);
        if (hit > 0) return json_reply(response, out, (size_t)hit);
    }
    /* Miss (or a key too large to cache): build the response exactly like
     * /query does, keep it, then replay it. */
    char q[512];
    int ql = snprintf(q, sizeof q, "name=%s&age=%s", name, age);
    int ol = pl_query_json(q, (size_t)ql, out, sizeof out);
    if (kl > 0 && (size_t)kl < sizeof key) cache_put(key, (size_t)kl, out, (size_t)ol);
    return json_reply(response, out, (size_t)ol);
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
