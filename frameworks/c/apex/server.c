#include <apex.h>
#include "payload.h"

#include <pthread.h>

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


/* --- cached routes --- (kept consistent with the active frameworks even
 * though this directory is shadow-disabled; see _disabled-apex/DISABLED.md) */

/* The complete plaintext payload, prepared before the server starts (a static
 * in the binary); the /cached-plaintext handler only replays it. */
static const char cached_plaintext[] = "Hello, World!";

/* A bounded, thread-safe cache of complete serialized JSON responses. The key
 * is "name\x01<age>" (the exact name and the parsed age, the same two
 * parameters /query reads); the value is the exact JSON body the /query
 * computation produces. One arbitrary entry is evicted when the fixed capacity
 * is reached; keys or values that do not fit bypass the cache. */
#define CACHE_SLOTS 8192u
#define CACHE_KEY_MAX 48u
#define CACHE_VAL_MAX 128u

struct apex_cache_slot {
    char key[CACHE_KEY_MAX];
    char val[CACHE_VAL_MAX];
    size_t val_len;
    int used;
};

static struct apex_cache_slot cache_table[CACHE_SLOTS];
static size_t cache_count;
static pthread_mutex_t cache_mu = PTHREAD_MUTEX_INITIALIZER;

static unsigned long cache_hash(const char *s, size_t n) {
    unsigned long h = 5381;
    for (size_t i = 0; i < n; i++) h = h * 33u + (unsigned char)s[i];
    return h;
}

static int cache_get(const char *key, size_t key_len, char *out, size_t outsz) {
    int found = 0;
    pthread_mutex_lock(&cache_mu);
    unsigned long h = cache_hash(key, key_len);
    for (unsigned long i = h % CACHE_SLOTS, probes = 0; probes < CACHE_SLOTS; probes++, i = (i + 1) % CACHE_SLOTS) {
        const struct apex_cache_slot *s = &cache_table[i];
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

static void cache_put(const char *key, size_t key_len, const char *body, size_t body_len) {
    if (key_len >= CACHE_KEY_MAX || body_len >= CACHE_VAL_MAX) return;
    pthread_mutex_lock(&cache_mu);
    unsigned long h = cache_hash(key, key_len);
    unsigned long victim = h % CACHE_SLOTS;
    int replaced = 0;
    for (unsigned long i = victim, probes = 0; probes < CACHE_SLOTS; probes++, i = (i + 1) % CACHE_SLOTS) {
        struct apex_cache_slot *s = &cache_table[i];
        if (!s->used) { victim = i; break; }
        if (strlen(s->key) == key_len && memcmp(s->key, key, key_len) == 0) { victim = i; replaced = 1; break; }
    }
    if (!replaced && cache_count >= CACHE_SLOTS) {
        if (cache_table[victim].used) cache_count--;
    }
    struct apex_cache_slot *s = &cache_table[victim];
    if (!s->used) cache_count++;
    memcpy(s->key, key, key_len);
    s->key[key_len] = 0;
    memcpy(s->val, body, body_len);
    s->val_len = body_len;
    s->used = 1;
    pthread_mutex_unlock(&cache_mu);
}

static void handle_cached_plaintext(apex_req_t *req, apex_res_t *res) {
    (void)req;
    apex_res_header(res, "Content-Type", "text/plain; charset=utf-8");
    apex_res_send(res, 200, cached_plaintext, sizeof(cached_plaintext) - 1);
}

static void handle_cached_query(apex_req_t *req, apex_res_t *res) {
    char name[256], age[64], out[1024];
    pl_query(req->query, req->query_len, "name", name, sizeof name);
    pl_query(req->query, req->query_len, "age", age, sizeof age);
    char key[CACHE_KEY_MAX];
    int kl = snprintf(key, sizeof key, "%s\x01%lld", name, pl_int(age));
    if (kl > 0 && (size_t)kl < sizeof key) {
        int hit = cache_get(key, (size_t)kl, out, sizeof out);
        if (hit > 0) { send_json(res, out, (size_t)hit); return; }
    }
    int ol = pl_query_json(req->query, req->query_len, out, sizeof out);
    if (kl > 0 && (size_t)kl < sizeof key) cache_put(key, (size_t)kl, out, (size_t)ol);
    send_json(res, out, (size_t)ol);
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


int main(void) {
    apex_app_t *app = apex_create();
    if (!app) return 1;
    apex_get(app, "/plaintext", handle_plaintext);
    apex_get(app, "/json", handle_json);
    apex_get(app, "/query", handle_query);
    apex_get(app, "/route/:id", handle_route);
    apex_post(app, "/json", handle_post_json);
    apex_get(app, "/headers", handle_headers);
    apex_get(app, "/cached-plaintext", handle_cached_plaintext);
    apex_get(app, "/cached-query", handle_cached_query);
    int status = apex_run(app, pl_port());
    apex_destroy(app);
    return status;
}
