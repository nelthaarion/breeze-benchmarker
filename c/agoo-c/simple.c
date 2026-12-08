// Copyright 2018 by Peter Ohler, All Rights Reserved

#include <stdio.h>
#include <string.h>

#include <agoo.h>
#include <agoo/log.h>
#include <agoo/page.h>
#include <agoo/res.h>
#include <agoo/server.h>

static agooText emptyResp = NULL;
static const struct _agooKeyVal text_headers[] = {
  {"Content-Type", "text/plain"}, {NULL, NULL}
};
static const struct _agooKeyVal json_headers[] = {
  {"Content-Type", "application/json"}, {NULL, NULL}
};
static const char *cached_keys[] = {"abcdefgh", "ijklmnop", "qrstuvwx"};

static void send_response(agooReq req, const char *body, int len, agooKeyVal headers) {
  agooText response = agoo_respond(200, body, len, headers);
  agoo_res_message_push(req->res, response);
}

static void empty_handler(agooReq req) {
  if (NULL == emptyResp) {
    emptyResp = agoo_respond(200, NULL, 0, NULL);
    agoo_text_ref(emptyResp);
  }
  agoo_res_message_push(req->res, emptyResp);
}

static void user_handler(agooReq req) {
  agooText t = agoo_respond(200, req->path.start + 6, req->path.len - 6, NULL);
  agoo_res_message_push(req->res, t);
}

static void plaintext_handler(agooReq req) {
  static const char body[] = "Hello, World!";
  send_response(req, body, (int)(sizeof(body) - 1), (agooKeyVal)text_headers);
}

static void json_handler(agooReq req) {
  const char *body = req->body.start ? req->body.start : "{}";
  int len = req->body.start ? (int)req->body.len : 2;
  send_response(req, body, len, (agooKeyVal)json_headers);
}

static void query_handler(agooReq req) {
  int len = 0;
  const char *value = agoo_req_query_value(req, "seed", 4, &len);
  send_response(req, value ? value : "", value ? len : 0, (agooKeyVal)text_headers);
}

static void path_handler(agooReq req) {
  static const char prefix[] = "/bench/path/";
  if (req->path.len <= sizeof(prefix) - 1) {
    send_response(req, "", 0, (agooKeyVal)text_headers);
    return;
  }
  send_response(req, req->path.start + sizeof(prefix) - 1,
                (int)(req->path.len - (sizeof(prefix) - 1)),
                (agooKeyVal)text_headers);
}

static void cached_plaintext_handler(agooReq req) {
  static const char body[] = "Hello, World!";
  send_response(req, body, (int)(sizeof(body) - 1), (agooKeyVal)text_headers);
}

static void cached_query_handler(agooReq req) {
  int len = 0;
  const char *key = agoo_req_query_value(req, "key", 3, &len);
  if (key) {
    for (size_t i = 0; i < sizeof(cached_keys) / sizeof(cached_keys[0]); ++i) {
      size_t n = strlen(cached_keys[i]);
      if ((size_t)len == n && 0 == memcmp(key, cached_keys[i], n)) {
        send_response(req, cached_keys[i], (int)n, (agooKeyVal)text_headers);
        return;
      }
    }
  }
  agooText response = agoo_respond(404, "", 0, (agooKeyVal)text_headers);
  agoo_res_message_push(req->res, response);
}

int main(int argc, char **argv) {
  struct _agooErr err = AGOO_ERR_INIT;
  int port = 3000;

  agoo_io_loop_ratio = 1.0;
  agoo_poll_wait = 0.01;

  if (AGOO_ERR_OK != agoo_init(&err, "simple")) {
    printf("Failed to initialize Agoo. %s\n", err.msg);
    return err.code;
  }
  agoo_server.thread_cnt = 1;
  agoo_pages_set_root(&err, ".");

  if (AGOO_ERR_OK != agoo_bind_to_port(&err, port)) {
    printf("Failed to bind to port %d. %s\n", port, err.msg);
    return err.code;
  }

  if (AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/", empty_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/user/*", user_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_POST, "/user", empty_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/bench/plaintext", plaintext_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_POST, "/bench/json", json_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/bench/query", query_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/bench/path/*", path_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/bench/cached/plaintext", cached_plaintext_handler, true) ||
      AGOO_ERR_OK !=
          agoo_add_func_hook(&err, AGOO_GET, "/bench/cached/query", cached_query_handler, true)) {
    return err.code;
  }

  if (AGOO_ERR_OK != agoo_start(&err, AGOO_VERSION)) {
    printf("%s\n", err.msg);
    return err.code;
  }
  return 0;
}
