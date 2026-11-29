use argan::{
    data::json::Json,
    handler::HandlerSetter,
    http::{HeaderValue, Method},
    request::RequestHead,
    response::{IntoResponse, IntoResponseResult, Response},
    Resource, Server,
};
use hyper_util::{rt::TokioExecutor, server::conn::auto::Builder};
use serde::{Deserialize, Serialize};

#[derive(Serialize)]
struct Msg {
    message: &'static str,
}

#[derive(Deserialize, Serialize)]
struct Q {
    name: String,
    age: i64,
}

#[derive(Deserialize)]
struct PostIn {
    name: String,
    values: Vec<i64>,
}

async fn plaintext() -> &'static str {
    "Hello, World!"
}

async fn message() -> Json<Msg> {
    Json(Msg { message: "Hello, World!" })
}

async fn query(head: RequestHead) -> Json<Q> {
    Json(head.query_params_as::<Q>().unwrap_or(Q { name: String::new(), age: 0 }))
}

// --- cached routes ---

// The complete plaintext payload, prepared before the server starts (a static
// in the binary) and kept in memory; the /cached-plaintext handler only replays it.
const CACHED_PLAINTEXT: &str = "Hello, World!";

// The key covers every input the /cached-query response depends on: the exact
// name and the parsed age, the same two parameters /query reads.
#[derive(PartialEq, Eq, Hash, Clone)]
struct QueryKey {
    name: String,
    age: i64,
}

struct CacheInner {
    m: std::collections::HashMap<QueryKey, Vec<u8>>,
}

static QUERY_CACHE: std::sync::OnceLock<std::sync::Mutex<CacheInner>> = std::sync::OnceLock::new();
const CACHE_CAP: usize = 8192;

// The cached-query response body: the cached serialized JSON for (name, age),
// built on a miss exactly like /query builds it (Json<T> serializes with serde_json).
fn cached_query_body(q: &Q) -> Vec<u8> {
    let key = QueryKey { name: q.name.clone(), age: q.age };
    let cache = QUERY_CACHE.get_or_init(|| std::sync::Mutex::new(CacheInner { m: std::collections::HashMap::new() }));
    if let Some(body) = cache.lock().unwrap().m.get(&key).cloned() {
        return body;
    }
    let body = serde_json::to_vec(q).unwrap();
    let mut g = cache.lock().unwrap();
    if g.m.len() >= CACHE_CAP {
        // bound the cache: drop one arbitrary entry
        if let Some(old) = g.m.keys().next().cloned() { g.m.remove(&old); }
    }
    g.m.insert(key, body.clone());
    body
}

async fn cached_plaintext() -> &'static str {
    CACHED_PLAINTEXT
}

async fn cached_query(head: RequestHead) -> Response {
    let q: Q = head.query_params_as::<Q>().unwrap_or(Q { name: String::new(), age: 0 });
    let body = cached_query_body(&q);
    // Replay the cached bytes verbatim through argan's own http types: the same
    // body Json<Q> would serialize, with the same application/json content type.
    let mut r = Response::new(argan::body::Body::from(body));
    r.headers_mut().insert(argan::http::header::CONTENT_TYPE, HeaderValue::from_static("application/json"));
    r
}

async fn route(head: RequestHead) -> Json<serde_json::Value> {
    let id: i64 = head.path_params_as::<i64>().unwrap_or(0);
    Json(serde_json::json!({ "id": id }))
}

async fn post_json(Json(b): Json<PostIn>) -> Json<serde_json::Value> {
    let sum: i64 = b.values.iter().sum();
    Json(serde_json::json!({ "name": b.name, "count": b.values.len(), "sum": sum }))
}

async fn headers(head: RequestHead) -> Response {
    let get = |k: &str| head.headers_ref().get(k).and_then(|v| v.to_str().ok()).unwrap_or("").to_string();
    let id = get("x-bench-id");
    let mut r = Json(serde_json::json!({ "id": id, "name": get("x-bench-name") })).into_response_result().expect("JSON response conversion");
    if let Ok(v) = HeaderValue::from_str(&id) {
        r.headers_mut().insert("x-echo-id", v);
    }
    r
}


#[tokio::main]
async fn main() {
    let port: u16 = std::env::var("PORT").ok().and_then(|p| p.parse().ok()).unwrap_or(8080);
    let mut root = Resource::new("/");

    root.subresource_mut("/plaintext").set_handler_for(Method::GET.to(plaintext));
    let json = root.subresource_mut("/json");
    json.set_handler_for(Method::GET.to(message));
    json.set_handler_for(Method::POST.to(post_json));
    root.subresource_mut("/query").set_handler_for(Method::GET.to(query));
    root.subresource_mut("/cached-plaintext").set_handler_for(Method::GET.to(cached_plaintext));
    root.subresource_mut("/cached-query").set_handler_for(Method::GET.to(cached_query));
    root.subresource_mut("/route/{id}").set_handler_for(Method::GET.to(route));
    root.subresource_mut("/headers").set_handler_for(Method::GET.to(headers));

    let service = root.into_arc_service();
    Server::new(Builder::new(TokioExecutor::new()))
        .serve(service, format!("0.0.0.0:{}", port).as_str())
        .await
        .unwrap();
}
