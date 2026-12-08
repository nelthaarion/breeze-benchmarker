#include <cwist/app.h>
#include <cwist/core/mem/gc.h>
#include <cwist/net/http/query.h>
#include <string.h>
static const char *cached_queries[] = {"abcdefgh", "ijklmnop", "qrstuvwx"};
static void set_type(cwist_http_response *r,const char *t){cwist_http_response_header_add(r,"Content-Type",t);}
static void text(cwist_http_response *r,const char *b){r->status_code=CWIST_HTTP_OK;set_type(r,"text/plain");cwist_sstring_assign(r->body,b?b:"");}
static void root(cwist_http_request*q,cwist_http_response*r){(void)q;text(r,"");}
static void user(cwist_http_request*q,cwist_http_response*r){text(r,cwist_query_map_get(q->path_params,"id"));}
static void post_user(cwist_http_request*q,cwist_http_response*r){(void)q;text(r,"");}
static void plain(cwist_http_request*q,cwist_http_response*r){(void)q;text(r,"Hello, World!");}
static void json(cwist_http_request*q,cwist_http_response*r){r->status_code=CWIST_HTTP_OK;set_type(r,"application/json");if(q->body)cwist_sstring_assign_len(r->body,q->body->data,q->body->size);else cwist_sstring_assign(r->body,"{}");}
static void query(cwist_http_request*q,cwist_http_response*r){text(r,cwist_query_map_get(q->query_params,"seed"));}
static void path(cwist_http_request*q,cwist_http_response*r){text(r,cwist_query_map_get(q->path_params,"id"));}
static void cached_plain(cwist_http_request*q,cwist_http_response*r){(void)q;text(r,"Hello, World!");}
static void cached_query(cwist_http_request*q,cwist_http_response*r){const char*k=cwist_query_map_get(q->query_params,"key");if(k)for(size_t i=0;i<3;i++)if(!strcmp(k,cached_queries[i])){text(r,k);return;}r->status_code=CWIST_HTTP_NOT_FOUND;set_type(r,"text/plain");cwist_sstring_assign(r->body,"");}
int main(void){cwist_full_gc(true);cwist_app*a=cwist_app_create();if(!a)return 1;
cwist_app_get(a,"/",root);cwist_app_get(a,"/user/:id",user);cwist_app_post(a,"/user",post_user);
cwist_app_get(a,"/bench/plaintext",plain);cwist_app_post(a,"/bench/json",json);cwist_app_get(a,"/bench/query",query);
cwist_app_get(a,"/bench/path/:id",path);cwist_app_get(a,"/bench/cached/plaintext",cached_plain);cwist_app_get(a,"/bench/cached/query",cached_query);
cwist_app_listen(a,3000);cwist_app_destroy(a);return 0;}
