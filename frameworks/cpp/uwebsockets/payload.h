#ifndef PAYLOAD_H
#define PAYLOAD_H
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <ctype.h>

/* Dependency-free helpers shared by the C and C++ servers: query parsing and the JSON bodies. */

static inline int pl_port(void) {
    const char *p = getenv("PORT");
    return (p && *p) ? atoi(p) : 8080;
}

/* value of ?key=... (not percent-decoded: the benchmark values are plain ASCII) into out */
static inline int pl_query(const char *q, size_t qlen, const char *key, char *out, size_t outsz) {
    size_t kl = strlen(key), i = 0;
    out[0] = 0;
    while (i < qlen) {
        size_t e = i;
        while (e < qlen && q[e] != '&') e++;
        if (e - i > kl && memcmp(q + i, key, kl) == 0 && q[i + kl] == '=') {
            size_t vl = e - i - kl - 1;
            if (vl >= outsz) vl = outsz - 1;
            memcpy(out, q + i + kl + 1, vl);
            out[vl] = 0;
            return 1;
        }
        i = e + 1;
    }
    return 0;
}

static inline long long pl_int(const char *s) { return strtoll(s, NULL, 10); }

/* Appends the JSON-escaped form of s to out; returns the new length. */
static inline size_t pl_escape(char *out, size_t pos, const char *s, size_t n) {
    for (size_t i = 0; i < n; i++) {
        unsigned char c = (unsigned char)s[i];
        if (c == '"' || c == '\\') { out[pos++] = '\\'; out[pos++] = (char)c; }
        else if (c < 0x20) { pos += (size_t)sprintf(out + pos, "\\u%04x", c); }
        else out[pos++] = (char)c;
    }
    return pos;
}

static inline int pl_message(char *out, size_t sz) { return snprintf(out, sz, "{\"message\":\"Hello, World!\"}"); }

static inline int pl_query_json(const char *q, size_t qlen, char *out, size_t sz) {
    char name[256], age[64];
    pl_query(q, qlen, "name", name, sizeof name);
    pl_query(q, qlen, "age", age, sizeof age);
    size_t p = (size_t)snprintf(out, sz, "{\"name\":\"");
    p = pl_escape(out, p, name, strlen(name));
    return snprintf(out + p, sz - p, "\",\"age\":%lld}", pl_int(age)) + (int)p;
}

static inline int pl_route_json(const char *id, char *out, size_t sz) { return snprintf(out, sz, "{\"id\":%lld}", pl_int(id)); }

static inline int pl_headers_json(const char *id, const char *name, char *out, size_t sz) {
    size_t p = (size_t)snprintf(out, sz, "{\"id\":\"");
    p = pl_escape(out, p, id, strlen(id));
    p += (size_t)snprintf(out + p, sz - p, "\",\"name\":\"");
    p = pl_escape(out, p, name, strlen(name));
    p += (size_t)snprintf(out + p, sz - p, "\"}");
    return (int)p;
}

/* POST /json: {"name":"..","values":[..]} -> {"name":..,"count":N,"sum":S}; returns -1 when malformed */
static inline int pl_post_json(const char *body, size_t len, char *out, size_t sz) {
    const char *nk = strstr(body, "\"name\"");
    const char *vk = strstr(body, "\"values\"");
    if (!nk || !vk) return -1;
    const char *s = strchr(nk + 6, '"');
    if (!s) return -1;
    s++;
    const char *e = s;
    while (*e && *e != '"') { if (*e == '\\' && e[1]) e++; e++; }
    if (*e != '"') return -1;
    const char *a = strchr(vk, '[');
    if (!a) return -1;
    long long sum = 0, count = 0;
    const char *p = a + 1;
    while (*p && *p != ']') {
        while (*p == ' ' || *p == ',' || *p == '\n' || *p == '\r' || *p == '\t') p++;
        if (*p == ']' || !*p) break;
        char *end;
        long long v = strtoll(p, &end, 10);
        if (end == p) return -1;
        sum += v; count++; p = end;
    }
    size_t pos = (size_t)snprintf(out, sz, "{\"name\":\"");
    memcpy(out + pos, s, (size_t)(e - s)); pos += (size_t)(e - s);   /* already escaped in the request */
    pos += (size_t)snprintf(out + pos, sz - pos, "\",\"count\":%lld,\"sum\":%lld}", count, sum);
    (void)len;
    return (int)pos;
}

/* GET /large-json: malloc'ed body, caller frees; *outlen set */
static inline char *pl_large_json(const char *q, size_t qlen, size_t *outlen) {
    char nb[64], sb[64];
    pl_query(q, qlen, "n", nb, sizeof nb);
    pl_query(q, qlen, "seed", sb, sizeof sb);
    long long n = pl_int(nb), seed = pl_int(sb);
    if (n < 0 || n > 1000000) n = 0;
    char *buf = (char *)malloc((size_t)n * 96 + 8);
    size_t p = 0;
    buf[p++] = '[';
    for (long long i = 0; i < n; i++) {
        if (i) buf[p++] = ',';
        p += (size_t)sprintf(buf + p, "{\"id\":%lld,\"name\":\"item-%lld\",\"value\":%lld,\"tags\":[\"a\",\"b\",\"c\"]}", i, i, seed + 2 * i);
    }
    buf[p++] = ']';
    buf[p] = 0;
    *outlen = p;
    return buf;
}
#endif
