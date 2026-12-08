/* Direct C STL HTTP server benchmark. */
#define FIO_EVERYTHING
#include "fio-stl/include.h"
#include <string.h>

static void set_type(fio_http_s *h, const char *type) {
  fio_http_response_header_set(h, FIO_STR_INFO1("content-type"),
                               (fio_str_info_s){.buf = type, .len = strlen(type)});
}
static void write_text(fio_http_s *h, const char *body, size_t len) {
  set_type(h, "text/plain");
  fio_http_write(h, .buf = body, .len = len, .copy = 1, .finish = 1);
}
static const char *query_value(fio_http_s *h, const char *key) {
  fio_str_info_s q = fio_http_query(h);
  size_t key_len = strlen(key);
  const char *p = q.buf;
  size_t left = q.len;
  while (left) {
    const char *end = memchr(p, '&', left);
    size_t part_len = end ? (size_t)(end - p) : left;
    if (part_len > key_len && !memcmp(p, key, key_len) && p[key_len] == '=') {
      static _Thread_local char value[256];
      size_t n = part_len - key_len - 1;
      if (n >= sizeof(value)) n = sizeof(value) - 1;
      memcpy(value, p + key_len + 1, n);
      value[n] = '\0';
      return value;
    }
    if (!end) break;
    left -= part_len + 1;
    p = end + 1;
  }
  return NULL;
}
static void respond_root(fio_http_s *h) {
  fio_str_info_s path = fio_http_path(h);
  if (path.len == 1 && fio_http_method_is_get(h)) { fio_http_finish(h); return; }
  fio_http_send_error_response(h, 404);
}
static void respond_user(fio_http_s *h) {
  fio_str_info_s path = fio_http_path(h);
  if (fio_http_method_is_post(h) && path.len == 1) { fio_http_finish(h); return; }
  if (fio_http_method_is_get(h) && path.len > 1) {
    fio_http_write(h, .buf = path.buf + 1, .len = path.len - 1, .copy = 1, .finish = 1);
    return;
  }
  fio_http_send_error_response(h, 404);
}
static void respond_bench(fio_http_s *h) {
  fio_str_info_s path = fio_http_path(h);
  if (fio_http_method_is_get(h) && path.len == 10 && !memcmp(path.buf, "/plaintext", 10)) {
    write_text(h, "Hello, World!", 13); return;
  }
  if (fio_http_method_is_post(h) && path.len == 5 && !memcmp(path.buf, "/json", 5)) {
    fio_str_info_s body = fio_http_body_read(h, fio_http_body_length(h));
    set_type(h, "application/json");
    fio_http_write(h, .buf = body.buf, .len = body.len, .copy = 1, .finish = 1); return;
  }
  if (fio_http_method_is_get(h) && path.len == 6 && !memcmp(path.buf, "/query", 6)) {
    const char *seed = query_value(h, "seed");
    write_text(h, seed ? seed : "", seed ? strlen(seed) : 0); return;
  }
  if (fio_http_method_is_get(h) && path.len > 6 && !memcmp(path.buf, "/path/", 6)) {
    write_text(h, path.buf + 6, path.len - 6); return;
  }
  if (fio_http_method_is_get(h) && path.len == 16 && !memcmp(path.buf, "/cached/plaintext", 16)) {
    write_text(h, "Hello, World!", 13); return;
  }
  if (fio_http_method_is_get(h) && path.len == 13 && !memcmp(path.buf, "/cached/query", 13)) {
    const char *key = query_value(h, "key");
    if (key && (!strcmp(key, "abcdefgh") || !strcmp(key, "ijklmnop") || !strcmp(key, "qrstuvwx")))
      write_text(h, key, strlen(key));
    else fio_http_send_error_response(h, 404);
    return;
  }
  fio_http_send_error_response(h, 404);
}
int main(void) {
  fio_http_listener_s *listener = fio_http_listen("0.0.0.0:3000", .on_http = respond_root);
  if (!listener || fio_http_route(listener, "/user", .on_http = respond_user) ||
      fio_http_route(listener, "/bench", .on_http = respond_bench)) return 1;
  fio_io_start(1);
  return 0;
}
